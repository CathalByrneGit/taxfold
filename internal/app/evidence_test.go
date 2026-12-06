package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readZip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

func TestEvidencePack(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Version = "v-test"
	aib, err := os.ReadFile(filepath.Join("..", "..", "testdata", "aib_2026.csv"))
	if err != nil {
		t.Fatal(err)
	}
	trades := []byte("date,asset,side,quantity,total_eur\n2026-03-01,GAIN,buy,1,100.00\n2026-05-01,GAIN,sell,1,250.00\n")
	for name, raw := range map[string][]byte{"aib.csv": aib, "trades.csv": trades} {
		if _, err := a.Import(name, raw, ""); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	pack, err := a.EvidencePack(2026, &buf)
	if err != nil {
		t.Fatal(err)
	}
	files := readZip(t, buf.Bytes())
	res, _ := a.Report(2026)
	for _, want := range []string{"README.txt", "report.md", "report.json", "files.json", "history.json", "queue.json", "values.json", "checks.json", "model-calls.json", "SHA256SUMS"} {
		if _, ok := files[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}
	for _, f := range res.Figures {
		var e Explanation
		if err := json.Unmarshal(files["figures/"+f.ID+".json"], &e); err != nil || e.Figure.ID != f.ID {
			t.Errorf("figure %s: %v", f.ID, err)
		}
	}
	// Sources are the imported bytes, unchanged, named by their SHA-256.
	for _, raw := range [][]byte{aib, trades} {
		sum := sha256.Sum256(raw)
		if got := files["sources/"+hex.EncodeToString(sum[:])]; !bytes.Equal(got, raw) {
			t.Errorf("source %x not kept unchanged", sum[:6])
		}
	}
	// Every file but SHA256SUMS is listed with its real checksum.
	sums := string(files["SHA256SUMS"])
	for name, b := range files {
		if name == "SHA256SUMS" {
			continue
		}
		sum := sha256.Sum256(b)
		if !strings.Contains(sums, hex.EncodeToString(sum[:])+"  "+name+"\n") {
			t.Errorf("SHA256SUMS lacks %s", name)
		}
	}
	if !strings.Contains(string(files["README.txt"]), "Not tax advice") || !strings.Contains(string(files["README.txt"]), "v-test") {
		t.Error("README must carry the notice and the version")
	}
	if strings.Contains(string(files["files.json"]), a.Dir) {
		t.Error("the pack must not carry the profile's path")
	}
	if len(pack.Entries) != len(files) || len(pack.Missing) != 0 {
		t.Errorf("manifest %d entries, zip %d; missing %v", len(pack.Entries), len(files), pack.Missing)
	}
	// The same profile gives the same zip.
	var again bytes.Buffer
	if _, err := a.EvidencePack(2026, &again); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), again.Bytes()) {
		t.Error("evidence pack is not deterministic")
	}
}
