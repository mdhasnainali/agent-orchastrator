// Package update finds the newest orch release on GitHub and installs it over the running binary.
package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Base is the GitHub page of the repo. Tests point it at a local server.
var Base = "https://github.com/mdhasnainali/agent-orchastrator"

// GitHub answers /releases/latest with a redirect to the newest tag, so no API call (and no rate limit) is needed.
var noRedirect = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

var download = &http.Client{Timeout: 2 * time.Minute}

// Latest returns the tag of the newest release, like "v1.2.0".
func Latest() (string, error) {
	resp, err := noRedirect.Get(Base + "/releases/latest")
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	_, tag, ok := strings.Cut(resp.Header.Get("Location"), "/releases/tag/")
	if !ok || tag == "" {
		return "", fmt.Errorf("no release found at %s/releases (HTTP %d)", Base, resp.StatusCode)
	}
	return tag, nil
}

// Cached is Latest, but asks GitHub at most once a day. The answer is kept in file.
func Cached(file string) (string, error) {
	if st, err := os.Stat(file); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		b, err := os.ReadFile(file)
		return strings.TrimSpace(string(b)), err
	}
	tag, err := Latest()
	// Saved even on error, so an offline machine waits a day before it asks again.
	if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		os.WriteFile(file, []byte(tag+"\n"), 0o644)
	}
	return tag, err
}

// Newer says if version latest is newer than current. Both look like "v1.2.3".
func Newer(latest, current string) bool {
	l, c := parse(latest), parse(current)
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// parse reads "v1.2.3" as [1 2 3]. A suffix like "-rc1" is ignored.
func parse(version string) [3]int {
	var out [3]int
	version, _, _ = strings.Cut(strings.TrimPrefix(version, "v"), "-")
	for i, part := range strings.SplitN(version, ".", 3) {
		out[i], _ = strconv.Atoi(part)
	}
	return out
}

// Asset is the release file for this system, like "orch_linux_amd64.tar.gz".
func Asset() string { return fmt.Sprintf("orch_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH) }

// Install downloads release tag, checks its SHA-256 and replaces the running binary. It returns the binary's path.
func Install(tag string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	bin, err := fetch(tag)
	if err != nil {
		return "", err
	}
	return exe, replace(exe, bin)
}

// fetch downloads the binary of release tag and checks it against checksums.txt.
func fetch(tag string) ([]byte, error) {
	url := Base + "/releases/download/" + tag + "/"
	archive, err := get(url + Asset())
	if err != nil {
		return nil, err
	}
	sums, err := get(url + "checksums.txt")
	if err != nil {
		return nil, err
	}
	if err := verify(archive, sums, Asset()); err != nil {
		return nil, err
	}
	return extract(archive)
}

func get(url string) ([]byte, error) {
	resp, err := download.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 200<<20))
}

// verify checks data against the line for name in a sha256sum file.
func verify(data, sums []byte, name string) error {
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != fields[0] {
				return fmt.Errorf("checksum mismatch for %s: the download is broken or changed", name)
			}
			return nil
		}
	}
	return fmt.Errorf("checksums.txt has no line for %s", name)
}

// extract returns the "orch" file from a .tar.gz.
func extract(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the archive has no orch file")
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(header.Name) == "orch" && header.Typeflag == tar.TypeReg {
			return io.ReadAll(reader)
		}
	}
}

// replace writes bin next to exe, then renames it over exe, so a failed write never leaves a broken binary.
func replace(exe string, bin []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".orch-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s (%w); reinstall with the install script, or run with sudo", filepath.Dir(exe), err)
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), exe)
}
