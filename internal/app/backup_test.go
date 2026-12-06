package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func TestBackupRestore(t *testing.T) {
	defer func(n uint32) { backupIterations = n }(backupIterations)
	backupIterations = 2000 // fast in tests; restore reads the count from the file

	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	storetest.Populate(t, a.S)
	if _, err := a.AddSavings(SavingsForm{Institution: "Example Bank", Opened: "2026-01-10", Amount: "1000", Rate: "2.5", Matures: "2027-01-10"}); err != nil {
		t.Fatal(err)
	}
	pass := []byte("correct horse battery")

	if _, err := a.Backup(&bytes.Buffer{}, []byte("short")); err == nil {
		t.Error("a short passphrase must be refused")
	}
	var buf bytes.Buffer
	info, err := a.Backup(&buf, pass)
	if err != nil {
		t.Fatal(err)
	}
	if info.Files == 0 || info.Records == 0 || info.Blobs != info.Files || info.Values != 1 {
		t.Fatalf("info = %+v", info)
	}
	// Nothing readable leaks into the file: not a description, not a file name.
	if bytes.Contains(buf.Bytes(), []byte("EXAMPLE")) || bytes.Contains(buf.Bytes(), []byte("aib_2026")) {
		t.Fatal("backup is not encrypted")
	}

	// Wrong passphrase, and a flipped byte: refused, nothing written.
	bad := t.TempDir()
	if _, err := Restore(bytes.NewReader(buf.Bytes()), []byte("wrong horse battery"), bad); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	damaged := bytes.Clone(buf.Bytes())
	damaged[len(damaged)/2] ^= 1
	if _, err := Restore(bytes.NewReader(damaged), pass, bad); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("damaged: %v", err)
	}
	if ents, _ := os.ReadDir(bad); len(ents) != 0 {
		t.Fatal("a failed restore left files behind")
	}
	if _, err := Restore(bytes.NewReader([]byte("not a backup at all, really")), pass, bad); err == nil {
		t.Fatal("garbage must be refused")
	}

	dst := filepath.Join(t.TempDir(), "restored")
	got, err := Restore(bytes.NewReader(buf.Bytes()), pass, dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Records != info.Records || got.Files != info.Files {
		t.Fatalf("restored %+v, backed up %+v", got, info)
	}
	b, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !reflect.DeepEqual(storetest.Take(a.S), storetest.Take(b.S)) || !reflect.DeepEqual(a.Values(), b.Values()) {
		t.Fatal("restored profile differs")
	}
	ra, _ := a.Report(2026)
	rb, _ := b.Report(2026)
	if !reflect.DeepEqual(ra.Figures, rb.Figures) {
		t.Fatal("restored profile computes different figures")
	}
	// The evidence pack needs the blobs: they came back byte for byte.
	var ea, eb bytes.Buffer
	if _, err := a.EvidencePack(2026, &ea); err != nil {
		t.Fatal(err)
	}
	if _, err := b.EvidencePack(2026, &eb); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ea.Bytes(), eb.Bytes()) {
		t.Fatal("evidence differs after restore")
	}
	// Never over an existing profile.
	if _, err := Restore(bytes.NewReader(buf.Bytes()), pass, dst); err == nil {
		t.Fatal("restore must not overwrite a profile")
	}
}
