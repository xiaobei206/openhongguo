package media

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func testMP4Box(kind string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
	copy(out[4:8], kind)
	copy(out[8:], payload)
	return out
}

func testHEVCVPS(requiredDPB uint64, level byte) []byte {
	var bits []byte
	writeBits := func(value uint64, count int) {
		for bit := count - 1; bit >= 0; bit-- {
			bits = append(bits, byte((value>>uint(bit))&1))
		}
	}
	writeUE := func(value uint64) {
		codeNum := value + 1
		width := 0
		for n := codeNum; n > 0; n >>= 1 {
			width++
		}
		writeBits(0, width-1)
		writeBits(codeNum, width)
	}

	// Minimal single-sublayer VPS prefix through sub_layer_ordering_info.
	writeBits(0, 12) // VPS id, layer flags and max layers
	writeBits(0, 3)  // max_sub_layers_minus1
	writeBits(0, 17) // temporal nesting flag and reserved bits
	writeBits(0, 88) // general profile/tier/compatibility/constraints
	writeBits(uint64(level), 8)
	writeBits(1, 1) // ordering information is present for every sublayer
	writeUE(requiredDPB - 1)
	writeUE(0)
	writeUE(0)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}

	nal := []byte{0x40, 0x01}
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1) | bits[i+j]
		}
		nal = append(nal, b)
	}
	return nal
}

func testHEVCMoov() []byte {
	hvcc := make([]byte, 23)
	hvcc[0], hvcc[1], hvcc[12], hvcc[22] = 1, 1, 186, 2

	vps := testHEVCVPS(8, 186)
	sps := make([]byte, 15)
	sps[0], sps[1] = 0x42, 0x01
	sps[14] = 186

	appendArray := func(nalType byte, nal []byte) {
		hvcc = append(hvcc, nalType, 0, 1, byte(len(nal)>>8), byte(len(nal)))
		hvcc = append(hvcc, nal...)
	}
	appendArray(0x20, vps)
	appendArray(0x21, sps)

	hvccBox := testMP4Box("hvcC", hvcc)
	entryPayload := make([]byte, 78)
	binary.BigEndian.PutUint16(entryPayload[24:26], 1920)
	binary.BigEndian.PutUint16(entryPayload[26:28], 1080)
	entryPayload = append(entryPayload, hvccBox...)
	entry := testMP4Box("hev1", entryPayload)

	stsdPayload := make([]byte, 8)
	binary.BigEndian.PutUint32(stsdPayload[4:8], 1)
	stsdPayload = append(stsdPayload, entry...)
	stsd := testMP4Box("stsd", stsdPayload)
	stbl := testMP4Box("stbl", stsd)
	minf := testMP4Box("minf", stbl)
	mdia := testMP4Box("mdia", minf)
	track := testMP4Box("trak", mdia)
	return testMP4Box("moov", track)
}

func TestHEVCLevelIDRespectsDPB(t *testing.T) {
	tests := []struct {
		name        string
		width       uint64
		height      uint64
		requiredDPB uint64
		want        byte
	}{
		{name: "1080p with six frames", width: 1920, height: 1080, requiredDPB: 6, want: 123},
		{name: "1080p with eight frames", width: 1920, height: 1080, requiredDPB: 8, want: 150},
		{name: "720p with seven frames", width: 1280, height: 720, requiredDPB: 7, want: 120},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := hevcLevelIDFor(test.width, test.height, test.requiredDPB); got != test.want {
				t.Fatalf("hevcLevelIDFor() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestParseHEVCVPSMaxDPB(t *testing.T) {
	for _, want := range []uint64{6, 8} {
		got, ok := parseHEVCVPSMaxDPB(testHEVCVPS(want, 186))
		if !ok || got != want {
			t.Fatalf("parseHEVCVPSMaxDPB() = %d, %v; want %d, true", got, ok, want)
		}
	}
	if _, ok := parseHEVCVPSMaxDPB([]byte{0x40, 0x01}); ok {
		t.Fatal("expected an incomplete VPS to be rejected")
	}
}

func TestPatchHEVCNALLevelSkipsEmulationPreventionByte(t *testing.T) {
	nal := []byte{0x40, 0x01, 0x00, 0x00, 0x03, 186}
	if !patchHEVCNALLevel(nal, 2, 150) {
		t.Fatal("expected the target RBSP byte to be patched")
	}
	if got := nal[5]; got != 150 {
		t.Fatalf("patched VPS level = %d, want 150", got)
	}
}
func TestNormalizeHEVCLevelRepairsHvccVPSAndSPS(t *testing.T) {
	moov := testHEVCMoov()
	if !patchHEVCLevel(moov) {
		t.Fatal("expected HEVC metadata to be normalized")
	}
	hvccAt := bytes.Index(moov, []byte("hvcC"))
	if hvccAt < 0 || hvccAt+16 >= len(moov) {
		t.Fatal("hvcC not found")
	}
	if got := moov[hvccAt+16]; got != 150 {
		t.Fatalf("hvcC level = %d, want 150", got)
	}
	vps, sps := false, false
	for i := 0; i+2 < len(moov); i++ {
		if i+18 <= len(moov) && moov[i] == 0x40 && moov[i+1] == 0x01 && moov[i+17] == 150 {
			vps = true
		}
		if i+15 <= len(moov) && moov[i] == 0x42 && moov[i+1] == 0x01 && moov[i+14] == 150 {
			sps = true
		}
	}
	if !vps || !sps {
		t.Fatalf("parameter-set levels not synchronized: VPS=%v SPS=%v", vps, sps)
	}
}

func TestNormalizeHEVCLevelFilePatchesOnlyMetadata(t *testing.T) {
	moov := testHEVCMoov()
	ftyp := testMP4Box("ftyp", []byte("isom0000"))
	mdat := testMP4Box("mdat", []byte("unchanged media payload"))
	path := filepath.Join(t.TempDir(), "episode.mp4")
	before := append(append(append([]byte(nil), ftyp...), moov...), mdat...)
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NormalizeHEVCLevelFile(path); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after[:len(ftyp)], ftyp) {
		t.Fatal("ftyp was modified")
	}
	if !bytes.Equal(after[len(ftyp)+len(moov):], mdat) {
		t.Fatal("media data was modified")
	}
	hvccAt := bytes.Index(after, []byte("hvcC"))
	if hvccAt < 0 || hvccAt+16 >= len(after) || after[hvccAt+16] != 150 {
		t.Fatalf("hvcC level was not persisted: offset=%d", hvccAt)
	}
}

func TestNormalizeHEVCLevelLeavesNonMP4Alone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-mp4.bin")
	if err := os.WriteFile(path, []byte("not an mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NormalizeHEVCLevelFile(path); err != nil {
		t.Fatal(err)
	}
}
