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

func testHEVCMoov() []byte {
	hvcc := make([]byte, 23)
	hvcc[0], hvcc[1], hvcc[12], hvcc[22] = 1, 1, 186, 2

	vps := make([]byte, 18)
	vps[0], vps[1] = 0x40, 0x01
	vps[17] = 186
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

func TestNormalizeHEVCLevelRepairsHvccVPSAndSPS(t *testing.T) {
	moov := testHEVCMoov()
	if !patchHEVCLevel(moov) {
		t.Fatal("expected HEVC metadata to be normalized")
	}
	hvccAt := bytes.Index(moov, []byte("hvcC"))
	if hvccAt < 0 || hvccAt+16 >= len(moov) {
		t.Fatal("hvcC not found")
	}
	if got := moov[hvccAt+16]; got != 123 {
		t.Fatalf("hvcC level = %d, want 123", got)
	}
	vps, sps := false, false
	for i := 0; i+2 < len(moov); i++ {
		if i+18 <= len(moov) && moov[i] == 0x40 && moov[i+1] == 0x01 && moov[i+17] == 123 {
			vps = true
		}
		if i+15 <= len(moov) && moov[i] == 0x42 && moov[i+1] == 0x01 && moov[i+14] == 123 {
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
	if hvccAt < 0 || hvccAt+16 >= len(after) || after[hvccAt+16] != 123 {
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
