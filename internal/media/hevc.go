package media

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

const maxHEVCMoovSize = 8 * 1024 * 1024

type mp4Box struct {
	start   int
	payload int
	end     int
	kind    string
}

func mp4Boxes(data []byte, start, end int) []mp4Box {
	if start < 0 || end < start || end > len(data) {
		return nil
	}
	var out []mp4Box
	for at := start; at+8 <= end; {
		size := uint64(binary.BigEndian.Uint32(data[at : at+4]))
		header := 8
		if size == 1 {
			if at+16 > end {
				break
			}
			size = binary.BigEndian.Uint64(data[at+8 : at+16])
			header = 16
		} else if size == 0 {
			size = uint64(end - at)
		}
		if size < uint64(header) || size > uint64(end-at) {
			break
		}
		boxEnd := at + int(size)
		out = append(out, mp4Box{
			start: at, payload: at + header, end: boxEnd,
			kind: string(data[at+4 : at+8]),
		})
		at = boxEnd
	}
	return out
}

func findMP4Box(data []byte, start, end int, kind string) (mp4Box, bool) {
	for _, box := range mp4Boxes(data, start, end) {
		if box.kind == kind {
			return box, true
		}
	}
	return mp4Box{}, false
}

func isVisualMP4Sample(kind string) bool {
	switch kind {
	case "encv", "avc1", "avc3", "hvc1", "hev1", "bvc2", "av01", "dvh1":
		return true
	default:
		return false
	}
}

func hevcLevelIDFor(width, height uint64) byte {
	// Level idc, MaxLumaPs and MaxLumaSr. Estimate at 60 fps and choose
	// the lowest level that can actually contain this frame size and rate.
	levels := []struct {
		idc       byte
		maxPs     uint64
		maxLumaSr uint64
	}{
		{30, 36_864, 552_960},
		{60, 122_880, 3_686_400},
		{63, 245_760, 7_372_800},
		{90, 552_960, 16_588_800},
		{93, 983_040, 33_177_600},
		{120, 2_228_224, 66_846_720},
		{123, 2_228_224, 133_693_440},
		{150, 8_912_896, 267_386_880},
		{153, 8_912_896, 534_773_760},
		{156, 8_912_896, 1_069_547_520},
		{180, 35_651_584, 1_069_547_520},
		{183, 35_651_584, 2_139_095_040},
		{186, 35_651_584, 4_278_190_080},
	}
	pixels := width * height
	rate := pixels * 60
	for _, level := range levels {
		if pixels <= level.maxPs && rate <= level.maxLumaSr {
			return level.idc
		}
	}
	return 186
}

func patchHEVCParameterSets(data []byte, hvcc mp4Box, level byte) bool {
	p := hvcc.payload
	if p+23 > hvcc.end {
		return false
	}
	arrayCount := int(data[p+22])
	at := p + 23
	changed := false
	for array := 0; array < arrayCount; array++ {
		if at+3 > hvcc.end {
			return changed
		}
		target := -1
		switch data[at] & 0x3f {
		case 32:
			target = 15 // VPS profile_tier_level.general_level_idc
		case 33:
			target = 12 // SPS profile_tier_level.general_level_idc
		}
		count := int(binary.BigEndian.Uint16(data[at+1 : at+3]))
		at += 3
		for n := 0; n < count; n++ {
			if at+2 > hvcc.end {
				return changed
			}
			length := int(binary.BigEndian.Uint16(data[at : at+2]))
			at += 2
			if at+length > hvcc.end {
				return changed
			}
			if target >= 0 && length > 2 {
				i, rbsp := at+2, 0
				for i < at+length {
					if rbsp == target {
						if data[i] != level {
							data[i] = level
							changed = true
						}
						break
					}
					// Skip emulation-prevention byte 0x03 when counting RBSP bytes.
					if i+2 < at+length && data[i] == 0 && data[i+1] == 0 && data[i+2] == 3 {
						i += 3
						rbsp += 2
						continue
					}
					i++
					rbsp++
				}
			}
			at += length
		}
	}
	return changed
}

func patchHEVCLevel(moovData []byte) bool {
	top, ok := findMP4Box(moovData, 0, len(moovData), "moov")
	if !ok {
		return false
	}
	changed := false
	for _, track := range mp4Boxes(moovData, top.payload, top.end) {
		if track.kind != "trak" {
			continue
		}
		mdia, ok := findMP4Box(moovData, track.payload, track.end, "mdia")
		if !ok {
			continue
		}
		minf, ok := findMP4Box(moovData, mdia.payload, mdia.end, "minf")
		if !ok {
			continue
		}
		stbl, ok := findMP4Box(moovData, minf.payload, minf.end, "stbl")
		if !ok {
			continue
		}
		stsd, ok := findMP4Box(moovData, stbl.payload, stbl.end, "stsd")
		if !ok || stsd.payload+8 > stsd.end {
			continue
		}
		for _, entry := range mp4Boxes(moovData, stsd.payload+8, stsd.end) {
			if !isVisualMP4Sample(entry.kind) || entry.payload+78 > entry.end {
				continue
			}
			width := uint64(binary.BigEndian.Uint16(moovData[entry.payload+24 : entry.payload+26]))
			height := uint64(binary.BigEndian.Uint16(moovData[entry.payload+26 : entry.payload+28]))
			if width == 0 || height == 0 {
				continue
			}
			hvcc, ok := findMP4Box(moovData, entry.payload+78, entry.end, "hvcC")
			if !ok || hvcc.payload+23 > hvcc.end {
				continue
			}
			target := hevcLevelIDFor(width, height)
			if moovData[hvcc.payload+12] <= target {
				continue
			}
			moovData[hvcc.payload+12] = target
			changed = true
			if patchHEVCParameterSets(moovData, hvcc, target) {
				changed = true
			}
		}
	}
	return changed
}

// NormalizeHEVCLevelFile repairs an over-declared HEVC level in an MP4 file.
// It patches same-size metadata in the moov box, so media offsets and samples
// remain unchanged. Files without HEVC metadata are left intact.
func NormalizeHEVCLevelFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	for offset := int64(0); offset+8 <= info.Size(); {
		var header [16]byte
		if _, err := file.ReadAt(header[:8], offset); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("read MP4 box header: %w", err)
		}
		size := uint64(binary.BigEndian.Uint32(header[:4]))
		headerSize := int64(8)
		if size == 1 {
			if offset+16 > info.Size() {
				return nil
			}
			if _, err := file.ReadAt(header[:16], offset); err != nil {
				return fmt.Errorf("read extended MP4 box header: %w", err)
			}
			size = binary.BigEndian.Uint64(header[8:16])
			headerSize = 16
		} else if size == 0 {
			size = uint64(info.Size() - offset)
		}
		if size < uint64(headerSize) || size > uint64(info.Size()-offset) {
			return nil
		}
		kind := string(header[4:8])
		if kind == "moov" {
			if size > maxHEVCMoovSize {
				return nil
			}
			moovData := make([]byte, int(size))
			if _, err := file.ReadAt(moovData, offset); err != nil {
				return fmt.Errorf("read MP4 moov box: %w", err)
			}
			if patchHEVCLevel(moovData) {
				if _, err := file.WriteAt(moovData, offset); err != nil {
					return fmt.Errorf("write normalized MP4 moov box: %w", err)
				}
			}
			return nil
		}
		offset += int64(size)
	}
	return nil
}
