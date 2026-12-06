package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/CathalByrneGit/taxfold/internal/store"
	"github.com/CathalByrneGit/taxfold/internal/store/sqlite"
)

// A backup file is a header followed by one AES-256-GCM sealed, gzipped tar
// archive (manifest.json, the database snapshot and every blob). The key comes from
// the passphrase with PBKDF2-HMAC-SHA256; the header is authenticated too.
//
//	magic "TAXFOLD-BACKUP-1\n" | iterations uint32 BE | salt [16] | nonce [12] | ciphertext
//
// Standard library only. Nothing is sent anywhere (AGENTS.md #8).
const backupMagic = "TAXFOLD-BACKUP-1\n"

// backupIterations follows OWASP's 2023 advice for PBKDF2-HMAC-SHA256.
// Tests lower it; restore reads the count from the file.
var backupIterations uint32 = 600_000

// MinPassphrase is the shortest passphrase a backup accepts.
const MinPassphrase = 12

// maxBackup bounds what restore will decrypt (the archive is held in memory).
const maxBackup = 2 << 30

// BackupInfo describes a backup: what the manifest inside it says.
type BackupInfo struct {
	Version string `json:"taxfold_version"`
	Created string `json:"created"`
	Files   int    `json:"files"`
	Records int    `json:"records"`
	Trades  int    `json:"trades"`
	Values  int    `json:"values"`
	Blobs   int    `json:"blobs"`
	Bytes   int    `json:"bytes"` // size of the encrypted file
}

// Backup writes an encrypted copy of the whole profile to w.
func (a *App) Backup(w io.Writer, passphrase []byte) (*BackupInfo, error) {
	if utf8.RuneCount(passphrase) < MinPassphrase {
		return nil, fmt.Errorf("backup: the passphrase needs at least %d characters", MinPassphrase)
	}
	// The unencrypted snapshot is staged inside the profile, never in a shared temp folder.
	tmp, err := os.MkdirTemp(a.Dir, ".backup-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if err := a.S.SnapshotTo(tmp); err != nil {
		return nil, err
	}
	db, err := os.ReadFile(filepath.Join(tmp, sqlite.FileName))
	if err != nil {
		return nil, err
	}
	info := &BackupInfo{Version: a.Version, Created: a.now().UTC().Format("2006-01-02T15:04:05Z"),
		Files: len(a.S.Files()), Records: len(a.S.Records()), Trades: len(a.S.Trades()), Values: len(a.S.Inputs())}
	var archive bytes.Buffer
	zw := gzip.NewWriter(&archive)
	tw := tar.NewWriter(zw)
	put := func(name string, data []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	entries, err := os.ReadDir(store.BlobDir(a.Dir))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var blobs []string
	for _, e := range entries {
		if e.Type().IsRegular() && isHash(e.Name()) {
			blobs = append(blobs, e.Name())
		}
	}
	info.Blobs = len(blobs)
	manifest, _ := json.MarshalIndent(info, "", "  ")
	if err := put("manifest.json", manifest); err != nil {
		return nil, err
	}
	if err := put(sqlite.FileName, db); err != nil {
		return nil, err
	}
	for _, h := range blobs {
		raw, err := os.ReadFile(filepath.Join(store.BlobDir(a.Dir), h))
		if err != nil {
			return nil, fmt.Errorf("backup: read blob %s: %w", h[:12], err)
		}
		if err := put("blobs/"+h, raw); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	sealed, err := seal(archive.Bytes(), passphrase)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(sealed); err != nil {
		return nil, err
	}
	info.Bytes = len(sealed)
	return info, nil
}

func seal(plain, passphrase []byte) ([]byte, error) {
	header := make([]byte, len(backupMagic)+4+16+12)
	copy(header, backupMagic)
	binary.BigEndian.PutUint32(header[len(backupMagic):], backupIterations)
	salt, nonce := header[len(backupMagic)+4:len(backupMagic)+20], header[len(backupMagic)+20:]
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	gcm, err := backupCipher(passphrase, salt, int(backupIterations))
	if err != nil {
		return nil, err
	}
	return gcm.Seal(header, nonce, plain, header), nil
}

func backupCipher(passphrase, salt []byte, iter int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, string(passphrase), salt, iter, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ErrBadPassphrase means the backup could not be decrypted: a wrong
// passphrase, or a damaged file (GCM cannot tell them apart).
var ErrBadPassphrase = errors.New("restore: wrong passphrase, or the backup file is damaged")

// Restore decrypts a backup into dir, which must not hold a profile yet. It
// checks every blob against its SHA-256 and opens the restored database
// before reporting success; on any error it removes what it wrote.
func Restore(r io.Reader, passphrase []byte, dir string) (info *BackupInfo, err error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBackup+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBackup {
		return nil, fmt.Errorf("restore: the file is larger than %d bytes", maxBackup)
	}
	hl := len(backupMagic) + 4 + 16 + 12
	if len(data) < hl || string(data[:len(backupMagic)]) != backupMagic {
		return nil, errors.New("restore: not a taxfold backup")
	}
	header := data[:hl]
	iter := binary.BigEndian.Uint32(header[len(backupMagic):])
	if iter < 1000 || iter > 50_000_000 {
		return nil, errors.New("restore: the backup header is damaged")
	}
	gcm, err := backupCipher(passphrase, header[len(backupMagic)+4:len(backupMagic)+20], int(iter))
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, header[len(backupMagic)+20:], data[hl:], header)
	if err != nil {
		return nil, ErrBadPassphrase
	}

	if _, err := os.Stat(filepath.Join(dir, sqlite.FileName)); err == nil {
		return nil, fmt.Errorf("restore: %s already holds a profile; restore into a new folder", dir)
	}
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
		return nil, fmt.Errorf("restore: %s is not empty; restore into a new folder", dir)
	}
	created := false
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		created = true
	}
	if err := os.MkdirAll(store.BlobDir(dir), 0o700); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if created {
				os.RemoveAll(dir)
			} else {
				os.Remove(filepath.Join(dir, sqlite.FileName))
				os.RemoveAll(store.BlobDir(dir))
			}
		}
	}()
	info = &BackupInfo{}
	zr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return nil, fmt.Errorf("restore: %w", err)
	}
	tr := tar.NewReader(io.LimitReader(zr, maxBackup))
	sawDB := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("restore: %w", err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("restore: %w", err)
		}
		switch name := h.Name; {
		case name == "manifest.json":
			if err := json.Unmarshal(body, info); err != nil {
				return nil, fmt.Errorf("restore: manifest: %w", err)
			}
		case name == sqlite.FileName:
			if err := os.WriteFile(filepath.Join(dir, sqlite.FileName), body, 0o600); err != nil {
				return nil, err
			}
			sawDB = true
		case strings.HasPrefix(name, "blobs/") && isHash(strings.TrimPrefix(name, "blobs/")):
			hash := strings.TrimPrefix(name, "blobs/")
			if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != hash {
				return nil, fmt.Errorf("restore: blob %s does not match its SHA-256", hash[:12])
			}
			if err := store.WriteBlob(dir, hash, body); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("restore: unexpected entry %q", name)
		}
	}
	if !sawDB {
		return nil, errors.New("restore: the backup holds no database")
	}
	a, err := Open(dir)
	if err != nil {
		return nil, fmt.Errorf("restore: the restored profile does not open: %w", err)
	}
	defer a.Close()
	if got := len(a.S.Records()); got != info.Records || len(a.S.Files()) != info.Files {
		return nil, fmt.Errorf("restore: the profile has %d records and %d files; the backup says %d and %d", got, len(a.S.Files()), info.Records, info.Files)
	}
	info.Bytes = len(data)
	return info, nil
}

func isHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
