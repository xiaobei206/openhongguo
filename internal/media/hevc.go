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

// hevcMaxDPBSize applies the HEVC level limits from Table A.8.
func hevcMaxDPBSize(maxLumaPS, lumaPS uint64) uint64 {
	if maxLumaPS == 0 {
		return 0
	}
	const maxDpbPicBuf uint64 = 6
	switch {
	case lumaPS <= maxLumaPS/4:
		return min(4*maxDpbPicBuf, 16)
	case lumaPS <= maxLumaPS/2:
		return min(2*maxDpbPicBuf, 16)
	case lumaPS <= (3*maxLumaPS)/4:
		return min((4*maxDpbPicBuf)/3, 16)
	default:
		return maxDpbPicBuf
	}
}

// hevcLevelIDFor chooses a level that fits the picture, a conservative 60 fps
// estimate, and the DPB capacity declared by the stream's VPS.
func hevcLevelIDFor(width, height, requiredDPB uint64) byte {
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
	if requiredDPB == 0 {
		requiredDPB = 8
	}
	lumaPS := width * height
	lumaSR := lumaPS * 60
	for _, level := range levels {
		if lumaPS <= level.maxPs &&
			lumaSR <= level.maxLumaSr &&
			hevcMaxDPBSize(level.maxPs, lumaPS) >= requiredDPB {
			return level.idc
		}
	}
	return 186
}

type hevcBitReader struct {
	data []byte
	pos  int
}

func (r *hevcBitReader) readBit() (uint8, bool) {
	if r.pos < 0 || r.pos >= len(r.data)*8 {
		return 0, false
	}
	bit := (r.data[r.pos/8] >> (7 - uint(r.pos&7))) & 1
	r.pos++
	return bit, true
}

func (r *hevcBitReader) readBits(count int) (uint32, bool) {
	if count < 0 || count > 32 {
		return 0, false
	}
	var value uint32
	for i := 0; i < count; i++ {
		bit, ok := r.readBit()
		if !ok {
			return 0, false
		}
		value = (value << 1) | uint32(bit)
	}
	return value, true
}

func (r *hevcBitReader) skipBits(count int) bool {
	if count < 0 || r.pos > len(r.data)*8-count {
		return false
	}
	r.pos += count
	return true
}

func (r *hevcBitReader) readUE() (uint64, bool) {
	leadingZeros := 0
	for {
		bit, ok := r.readBit()
		if !ok {
			return 0, false
		}
		if bit != 0 {
			break
		}
		leadingZeros++
		if leadingZeros > 31 {
			return 0, false
		}
	}
	if leadingZeros == 0 {
		return 0, true
	}
	suffix, ok := r.readBits(leadingZeros)
	if !ok {
		return 0, false
	}
	return (uint64(1) << uint(leadingZeros)) - 1 + uint64(suffix), true
}

// parseHEVCVPSMaxDPB reads the largest vps_max_dec_pic_buffering_minus1
// value in a VPS and converts it to a frame count.
func parseHEVCVPSMaxDPB(nal []byte) (uint64, bool) {
	if len(nal) <= 2 {
		return 0, false
	}
	rbsp := make([]byte, 0, len(nal)-2)
	zeroCount := 0
	for _, b := range nal[2:] {
		if zeroCount == 2 && b == 3 {
			zeroCount = 0
			continue
		}
		rbsp = append(rbsp, b)
		if b == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
	}

	reader := hevcBitReader{data: rbsp}
	if !reader.skipBits(12) {
		return 0, false
	}
	maxSubLayersMinus1, ok := reader.readBits(3)
	if !ok || maxSubLayersMinus1 > 6 {
		return 0, false
	}
	if !reader.skipBits(17 + 96) {
		return 0, false
	}

	type subLayerFlags struct {
		profilePresent bool
		levelPresent   bool
	}
	var flags [7]subLayerFlags
	for i := 0; i < int(maxSubLayersMinus1); i++ {
		profile, ok := reader.readBit()
		if !ok {
			return 0, false
		}
		level, ok := reader.readBit()
		if !ok {
			return 0, false
		}
		flags[i] = subLayerFlags{profilePresent: profile != 0, levelPresent: level != 0}
	}
	if maxSubLayersMinus1 > 0 {
		if !reader.skipBits((8 - int(maxSubLayersMinus1)) * 2) {
			return 0, false
		}
	}
	for _, flag := range flags[:maxSubLayersMinus1] {
		if flag.profilePresent && !reader.skipBits(88) {
			return 0, false
		}
		if flag.levelPresent && !reader.skipBits(8) {
			return 0, false
		}
	}

	orderingPresent, ok := reader.readBit()
	if !ok {
		return 0, false
	}
	firstLayer := 0
	if orderingPresent == 0 {
		firstLayer = int(maxSubLayersMinus1)
	}
	maxDPB := uint64(1)
	for layer := firstLayer; layer <= int(maxSubLayersMinus1); layer++ {
		bufferingMinus1, ok := reader.readUE()
		if !ok {
			return 0, false
		}
		if _, ok := reader.readUE(); !ok {
			return 0, false
		}
		if _, ok := reader.readUE(); !ok {
			return 0, false
		}
		if frames := bufferingMinus1 + 1; frames > maxDPB {
			maxDPB = frames
		}
	}
	return min(maxDPB, 16), true
}

// hvccRequiredDPB reads the VPS parameter-set arrays from hvcC. If the VPS
// is absent or malformed, use a conservative eight-frame requirement.
func hvccRequiredDPB(data []byte, hvcc mp4Box) uint64 {
	const fallbackDPB uint64 = 8
	p := hvcc.payload
	if p+23 > hvcc.end {
		return fallbackDPB
	}
	arrayCount := int(data[p+22])
	at := p + 23
	for array := 0; array < arrayCount; array++ {
		if at+3 > hvcc.end {
			return fallbackDPB
		}
		nalType := data[at] & 0x3f
		nalCount := int(binary.BigEndian.Uint16(data[at+1 : at+3]))
		at += 3
		for n := 0; n < nalCount; n++ {
			if at+2 > hvcc.end {
				return fallbackDPB
			}
			length := int(binary.BigEndian.Uint16(data[at : at+2]))
			at += 2
			if at+length > hvcc.end {
				return fallbackDPB
			}
			if nalType == 32 {
				if required, ok := parseHEVCVPSMaxDPB(data[at : at+length]); ok {
					return required
				}
			}
			at += length
		}
	}
	return fallbackDPB
}

// patchHEVCNALLevel rewrites one RBSP byte while skipping emulation-prevention
// bytes in the encapsulating NAL unit.
func patchHEVCNALLevel(nal []byte, target int, level byte) bool {
	if len(nal) <= 2 {
		return false
	}
	rbspByte := 0
	zeroCount := 0
	for i := 2; i < len(nal); i++ {
		if zeroCount == 2 && nal[i] == 3 {
			zeroCount = 0
			continue
		}
		if rbspByte == target {
			if nal[i] == level {
				return false
			}
			nal[i] = level
			return true
		}
		if nal[i] == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
		rbspByte++
	}
	return false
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
			if target >= 0 && patchHEVCNALLevel(data[at:at+length], target, level) {
				changed = true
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
			requiredDPB := hvccRequiredDPB(moovData, hvcc)
			target := hevcLevelIDFor(width, height, requiredDPB)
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
