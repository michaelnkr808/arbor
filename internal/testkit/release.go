package testkit

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

type Release struct {
	mu       sync.Mutex
	Latest   string
	Location string
	Status   int
	Files    map[string][]byte
	Hold     map[string]bool
	asked    []*http.Request
	Server   *httptest.Server
}

func ReleaseArchive() string {
	system := runtime.GOOS
	if system == "darwin" {
		system = "macos"
	}
	return "arbor-" + system + "-" + runtime.GOARCH + ".tar.gz"
}

func ReleaseScript(version string) string { return "#!/bin/sh\necho 'arbor " + version + "'\n" }

func PackRelease(t testing.TB, name string, kind byte, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	h := &tar.Header{Name: name, Typeflag: kind, Mode: 0o755}
	if kind == tar.TypeReg {
		h.Size = int64(len(body))
	} else {
		h.Linkname = body
	}
	if err := tw.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if kind == tar.TypeReg {
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (r *Release) Put(archive []byte) {
	sum := sha256.Sum256(archive)
	r.Files = map[string][]byte{
		ReleaseArchive(): archive,
		"SHA256SUMS":     []byte(strings.Repeat("0", 64) + "  other.tar.gz\n" + hex.EncodeToString(sum[:]) + "  " + ReleaseArchive() + "\n"),
	}
}

func (r *Release) Requests() []*http.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

func (r *Release) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.asked = append(r.asked, req)
	latest, location, status, files, hold := r.Latest, r.Location, r.Status, maps.Clone(r.Files), maps.Clone(r.Hold)
	r.mu.Unlock()
	if req.URL.Path == "/releases/latest" {
		if location == "" {
			location = r.Server.URL + "/releases/tag/v" + latest
		}
		if hold["latest"] {
			<-req.Context().Done()
			return
		}
		w.Header().Set("Location", location)
		w.WriteHeader(status)
		return
	}
	name := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
	if to, ok := strings.CutPrefix(req.URL.Path, "/releases/download/v"+latest+"/"); ok {
		http.Redirect(w, req, r.Server.URL+"/store/"+to, http.StatusFound)
		return
	}
	data, ok := files[name]
	if !ok {
		http.NotFound(w, req)
		return
	}
	if hold[name] {
		_, _ = w.Write(data[:len(data)/2])
		w.(http.Flusher).Flush()
		<-req.Context().Done()
		return
	}
	_, _ = w.Write(data)
}

func NewRelease(t testing.TB, latest string, program []byte) *Release {
	t.Helper()
	r := &Release{Latest: latest, Status: http.StatusFound, Hold: map[string]bool{}}
	r.Server = httptest.NewTLSServer(r)
	t.Cleanup(r.Server.Close)
	t.Cleanup(r.Server.CloseClientConnections)
	r.Put(PackRelease(t, "arbor", tar.TypeReg, string(program)))
	return r
}

func (r *Release) Set(change func(*Release)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r)
}
