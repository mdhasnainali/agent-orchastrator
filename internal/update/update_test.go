package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v1.2.0", "v1.1.9", true},
		{"v1.10.0", "v1.9.0", true},
		{"v1.2.0", "v1.2.0", false},
		{"v1.1.0", "v1.2.0", false},
		{"v2.0.0", "v1.99.99", true},
		{"v1.2.0", "v1.2.0-rc1", false},
	}
	for _, c := range cases {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func tarball(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg})
	tw.Write(data)
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves one release the way github.com does.
func fakeGitHub(t *testing.T, archive []byte, sums string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v1.2.0", http.StatusFound)
	})
	mux.HandleFunc("/releases/download/v1.2.0/"+Asset(), func(w http.ResponseWriter, _ *http.Request) { w.Write(archive) })
	mux.HandleFunc("/releases/download/v1.2.0/checksums.txt", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(sums)) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	old := Base
	Base = server.URL
	t.Cleanup(func() { Base = old })
}

func TestLatestAndFetch(t *testing.T) {
	archive := tarball(t, "orch", []byte("new binary"))
	sum := sha256.Sum256(archive)
	fakeGitHub(t, archive, hex.EncodeToString(sum[:])+"  "+Asset()+"\n")

	tag, err := Latest()
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("Latest() = %q, %v", tag, err)
	}
	bin, err := fetch(tag)
	if err != nil || string(bin) != "new binary" {
		t.Fatalf("fetch() = %q, %v", bin, err)
	}
}

func TestCachedAsksOncePerDay(t *testing.T) {
	fakeGitHub(t, nil, "")
	file := filepath.Join(t.TempDir(), "sub", "latest-version")
	if tag, err := Cached(file); err != nil || tag != "v1.2.0" {
		t.Fatalf("first Cached() = %q, %v", tag, err)
	}
	Base = "http://127.0.0.1:1" // GitHub now unreachable: the answer must come from the file
	if tag, err := Cached(file); err != nil || tag != "v1.2.0" {
		t.Fatalf("second Cached() = %q, %v", tag, err)
	}
}

func TestFetchRejectsBadChecksum(t *testing.T) {
	fakeGitHub(t, tarball(t, "orch", []byte("evil")), "0000  "+Asset()+"\n")
	if _, err := fetch("v1.2.0"); err == nil {
		t.Fatal("fetch accepted a file with the wrong checksum")
	}
}

func TestReplace(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "orch")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := replace(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	st, _ := os.Stat(exe)
	if string(got) != "new" || st.Mode().Perm() != 0o755 {
		t.Fatalf("got %q mode %v", got, st.Mode().Perm())
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
