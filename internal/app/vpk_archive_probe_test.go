package app

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vpk-manager/internal/parser"

	"l4d2-manager-next/pkg/valve/vpk"
)

func TestScanVPKFilesRecognizesRenamedArchives(t *testing.T) {
	root := t.TempDir()
	a := &App{}
	if err := a.SetRootDirectory(root); err != nil {
		t.Fatal(err)
	}

	mod := []archiveFixtureEntry{{"materials/example.txt", "fixture content"}}
	zip := makeZipFixture(t, mod)
	sevenZip := make7zFixture(mod[0])
	rar4 := makeRAR4Fixture(mod)
	rar5 := makeSolidRAR5Fixture(t)
	original := binary.LittleEndian.AppendUint32(nil, vpk.Magic)
	original = binary.LittleEndian.AppendUint32(original, 1)
	original = binary.LittleEndian.AppendUint32(original, 1)
	original = append(original, 0)
	damagedVPK := append(append([]byte{}, original[:12]...), 'x')
	unsupported := append([]byte{}, original...)
	binary.LittleEndian.PutUint32(unsupported[4:], 3)
	bad7zCRC := append([]byte{}, sevenZip...)
	bad7zCRC[len(bad7zCRC)-1] ^= 1
	badRarCRC := append([]byte{}, rar5...)
	badRarCRC[8] ^= 1

	for _, tc := range []struct {
		relPath string
		data    []byte
		format  string
		wantErr string
	}{
		{"ordinary.vpk", original, "", ""},
		{"伪装 ZIP.vpk", zip, "ZIP", "vpk: invalid magic: "},
		{"empty.zip.vpk", makeZipFixture(t, nil), "ZIP", "vpk: invalid magic: "},
		{"workshop/1234.vpk", sevenZip, "7z", "vpk: invalid magic: "},
		{"workshop/nested/rar4.vpk", rar4, "RAR", "vpk: invalid magic: "},
		{"disabled/rar5.vpk", rar5, "RAR", "vpk: invalid magic: "},
		{"truncated-zip.vpk", zip[:len(zip)-22], "", "vpk: invalid magic: "},
		{"bad-7z-crc.vpk", bad7zCRC, "", "vpk: invalid magic: "},
		{"truncated-rar4.vpk", rar4[:16], "", "vpk: invalid magic: "},
		{"bad-rar5-crc.vpk", badRarCRC, "", "vpk: invalid magic: "},
		{"unknown.vpk", []byte("invalid test file"), "", "vpk: invalid magic: "},
		{"short.vpk", original[:10], "", "vpk: reading header: "},
		{"damaged.vpk", damagedVPK, "", "vpk: reading tree: "},
		{"unsupported-version.vpk", unsupported, "", "vpk: unsupported version: "},
	} {
		t.Run(tc.relPath, func(t *testing.T) {
			path := filepath.Join(root, tc.relPath)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}

			result, err := scanVPKFile(path, vpkScanOptions{rootDir: root}, nil)
			if tc.wantErr == "" {
				if err != nil || result == nil || result.File.Path != path {
					t.Fatalf("expected a parsed Mod at %q, got %v, %v", path, result, err)
				}
				return
			}
			if err == nil || result != nil || !strings.HasPrefix(err.Error(), tc.wantErr) {
				t.Fatalf("expected original error starting with %q, got %v, %v", tc.wantErr, result, err)
			}
			var archiveErr *parser.ArchiveFormatError
			if !errors.As(err, &archiveErr) {
				if tc.format != "" {
					t.Fatalf("expected archive format %q, got %v", tc.format, err)
				}
				return
			}
			if archiveErr.Format != tc.format || err.Error() != archiveErr.Unwrap().Error() {
				t.Fatalf("expected format %q and the original error, got %q, %v", tc.format, archiveErr.Format, err)
			}
		})
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	mods := a.GetVPKFiles()
	if len(mods) != 1 || mods[0].Name != "ordinary.vpk" {
		t.Fatalf("expected only the valid VPK in the Mod list, got %v", mods)
	}
}
