package service

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"

	"github.com/netdefense-io/NDCLI/internal/config"
)

// keptExtensions are the extensions a downloaded attachment keeps: data and
// document types that no desktop or shell runs when the file is opened.
// Anything else (.exe, .lnk, .command, .desktop, .sh, ...) is dropped, so a
// name chosen by another member can never make the file executable by a
// double-click.
var keptExtensions = map[string]bool{
	".txt": true, ".log": true, ".csv": true, ".json": true, ".xml": true,
	".yaml": true, ".yml": true, ".conf": true, ".cfg": true,
	".pcap": true, ".pcapng": true, ".pdf": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".zip": true, ".gz": true, ".tgz": true, ".tar": true, ".bin": true,
}

var downloadSuffixEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// downloadName is the name an attachment is saved under. The stored
// filename is chosen by whoever uploaded it, so it is never used: a name
// like .zshenv would land as a startup file. The result is
// netdefense-<code>-<8 random characters>, plus the original extension when
// it is in keptExtensions.
func downloadName(code, filename string) (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to pick a file name: %w", err)
	}
	name := "netdefense-" + code + "-" + strings.ToLower(downloadSuffixEncoding.EncodeToString(b[:]))
	if ext := strings.ToLower(filepath.Ext(filename)); keptExtensions[ext] {
		name += ext
	}
	return name, nil
}

// refuseOwnFile refuses to upload one of ndcli's own configuration or
// credential files: anything in ndcli's configuration directory, the
// configuration file in use, and the file-storage auth files (auth.json and
// its per-host auth-<host>.json). opened is the file about to be sent; it
// is compared by identity (os.SameFile), not by name.
func refuseOwnFile(path string, opened os.FileInfo) error {
	for _, own := range ownFiles() {
		if fi, err := os.Stat(own); err == nil && os.SameFile(fi, opened) {
			return &Error{
				Code:    CodeInvalidInput,
				Message: fmt.Sprintf("%s is one of ndcli's own configuration or credential files and is never uploaded", path),
			}
		}
	}
	return nil
}

// ownFiles lists the paths of ndcli's own configuration and credential
// files that exist now.
func ownFiles() []string {
	var own []string
	_ = filepath.WalkDir(filepath.Join(xdg.ConfigHome, "ndcli"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			own = append(own, p)
		}
		return nil
	})
	if conf := config.GetConfigFilePath(); conf != "" {
		own = append(own, conf)
	}
	if auth := config.GetAuthFilePath(); auth != "" {
		ext := filepath.Ext(auth)
		stem := strings.TrimSuffix(filepath.Base(auth), ext)
		entries, _ := os.ReadDir(filepath.Dir(auth))
		for _, e := range entries {
			name := e.Name()
			if strings.HasSuffix(name, ext) && (name == stem+ext || strings.HasPrefix(name, stem+"-")) {
				own = append(own, filepath.Join(filepath.Dir(auth), name))
			}
		}
	}
	return own
}

// resolved returns path with symlinks resolved, or the cleaned absolute
// path when it does not exist (nothing to resolve, and nothing to upload).
func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

// within reports whether path is dir or inside it. Both must be absolute
// and already resolved.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// UploadDirsKey is the config.yaml key that lists the directories
// netdefense-mcp may upload from.
const UploadDirsKey = "mcp.attachment_dirs"

// DownloadDirKey is the config.yaml key naming the directory
// netdefense-mcp saves downloads in.
const DownloadDirKey = "mcp.download_dir"

// ExpandHome turns ~ and a leading ~/ into the home directory.
func ExpandHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

// ConfineUploadsTo limits every attachment upload of this Service to files
// inside dirs (each with its subtree, symlinks resolved). An empty list
// refuses every upload. ~ and a leading ~/ are the home directory. An entry
// that is still not absolute is ignored, since a path relative to wherever
// the server was started means nothing to the person who wrote it; the
// ignored entries are returned for the caller to report.
func (s *Service) ConfineUploadsTo(dirs []string) (ignored []string) {
	s.confineUploads = true
	s.uploadDirs = nil
	for _, entry := range dirs {
		d := ExpandHome(entry)
		if !filepath.IsAbs(d) {
			ignored = append(ignored, entry)
			continue
		}
		s.uploadDirs = append(s.uploadDirs, resolved(d))
	}
	return ignored
}

// CheckUploadPath refuses, as an upload would, a path outside the
// directories ConfineUploadsTo allows. A path that does not resolve is judged
// as written, so the answer tells nothing about what exists outside them.
func (s *Service) CheckUploadPath(path string) error {
	if !s.confineUploads {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return &Error{Code: CodeInvalidInput, Message: fmt.Sprintf("cannot read %s: %v", path, err), Err: err}
	}
	real := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		real = r
	}
	return s.refuseOutsideUploadDirs(path, real)
}

// refuseOutsideUploadDirs applies ConfineUploadsTo. real is the path with
// symlinks resolved.
func (s *Service) refuseOutsideUploadDirs(path, real string) error {
	if !s.confineUploads {
		return nil
	}
	if len(s.uploadDirs) == 0 {
		return &Error{
			Code: CodeInvalidInput,
			Message: fmt.Sprintf("uploads from this server are off: no directory is listed under %s in ndcli's config file (%s); "+
				"ask the user to add one, or to upload with ndcli", UploadDirsKey, config.GetConfigFilePath()),
		}
	}
	for _, dir := range s.uploadDirs {
		if within(real, dir) {
			return nil
		}
	}
	return &Error{
		Code: CodeInvalidInput,
		Message: fmt.Sprintf("%s is outside the directories listed under %s (%s); ask the user to move the file there, or to upload it with ndcli",
			path, UploadDirsKey, strings.Join(s.uploadDirs, ", ")),
	}
}
