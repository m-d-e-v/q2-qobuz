package cache

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	if n := Name(AlbumPrefix(2, 3, 2, 20), "A: B/C?", "123"); n != "2-03 A - B-C [123].flac" || TrackID(n) != "123" {
		t.Fatal(n)
	}
	if n := Name(AlbumPrefix(1, 7, 1, 9), strings.Repeat("é", 200), "9"); len(n) > MaxFile || TrackID(n) != "9" {
		t.Fatal(len(n), n)
	}
	// A box of 12 discs and 140 tracks sorts by name as it plays.
	if a, b := AlbumPrefix(2, 105, 12, 140), AlbumPrefix(10, 1, 12, 140); a != "02-105" || b != "10-001" || a > b {
		t.Fatal(a, b)
	}
	if LikedPrefix(1700000001) >= LikedPrefix(1700000000) {
		t.Error("newer liked must sort first")
	}
	if TrackID("cover.jpg") != "" || TrackID(".name") != "" || TrackID("._02 Gallipoli [55798354].flac") != "" {
		t.Error("not a track")
	}
}

// folder is a valid name's folder, for the tests.
func folder(c *Cache, ctx string) string {
	dir, _ := c.Folder(ctx)
	return dir
}

func TestValid(t *testing.T) {
	for _, ok := range []string{"liked", "album-0886447515697", "album-lt3l7d4rmhtcb", "playlist-123"} {
		if !Valid(ok) {
			t.Error("refused", ok)
		}
	}
	for _, bad := range []string{"", "album-", "album-/../../..", "album-1/2", "playlist-..", "Liked", "covers", "album-1 ", ".."} {
		if Valid(bad) {
			t.Error("took", bad)
		}
	}
	c := &Cache{Dir: t.TempDir()}
	if dir, ok := c.Folder("album-/../../.."); ok || dir != "" {
		t.Fatal("a path outside the cache:", dir)
	}
	if c.RemoveContext("album-/../..") != 0 || len(c.Files("../..")) != 0 {
		t.Fatal("reached outside the cache")
	}
	c.Label("../x", "Nope")
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.Dir), "x")); err == nil {
		t.Fatal("labelled a folder outside the cache")
	}
}

func TestTotalsAndRemoval(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	put := func(ctx, name string, size int, age time.Duration) string {
		p := filepath.Join(folder(c, ctx), name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, size), 0o644)
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	c.Label("album-1", "Record")
	put("album-1", "01 A [1].flac", 100, 3*time.Hour)
	put("album-1", "02 B [2].flac", 100, 2*time.Hour)
	put("playlist-5", "0001 C [3].flac", 100, 4*time.Hour)
	if ctxs := c.Contexts(); len(ctxs) != 2 || ctxs[0].Label != "Record" || ctxs[0].Files != 2 {
		t.Fatalf("%+v", ctxs)
	}
	// A download counted as it lands: the totals never walk the card again.
	put("album-1", "03 C [9].flac", 50, 0)
	if b, n := c.Usage(); b != 300 || n != 3 {
		t.Fatalf("before Added: %d bytes, %d files", b, n) // still the totals read once
	}
	c.Added("album-1")
	if b, n := c.Usage(); b != 350 || n != 4 {
		t.Fatalf("after Added: %d bytes, %d files", b, n)
	}
	if err := c.Remove("album-1", "1"); err != nil {
		t.Fatal(err)
	}
	if b, n := c.Usage(); b != 250 || n != 3 {
		t.Fatalf("after Remove: %d bytes, %d files", b, n)
	}
	if c.RemoveContext("album-1") != 2 {
		t.Fatal("RemoveContext")
	}
	if _, err := os.Stat(folder(c, "album-1")); !os.IsNotExist(err) {
		t.Error("folder kept")
	}
	if b, n := c.Usage(); b != 100 || n != 1 {
		t.Fatalf("after RemoveContext: %d bytes, %d files", b, n)
	}
	if _, ok := c.Anywhere("3"); !ok {
		t.Error("the other folder's track gone")
	}
	if c.Renumber("playlist-5", map[string]string{"3": "0002 C [3].flac"}) != 1 || c.Files("playlist-5")["3"] != filepath.Join(folder(c, "playlist-5"), "0002 C [3].flac") {
		t.Error("renumber")
	}
	put("playlist-5", "0001 D [4].mp3", 100, time.Hour) // an MP3 stays one
	if c.Renumber("playlist-5", map[string]string{"4": "0003 D [4].flac"}) != 1 || c.Files("playlist-5")["4"] != filepath.Join(folder(c, "playlist-5"), "0003 D [4].mp3") {
		t.Error("renumber an MP3:", c.Files("playlist-5"))
	}
	c.Forget() // the card was away: read again
	if b, n := c.Usage(); b != 200 || n != 2 {
		t.Fatalf("after Forget: %d bytes, %d files", b, n)
	}
	if c.RemoveAll() != 2 || len(c.Contexts()) != 0 {
		t.Fatal("RemoveAll")
	}
	if left, _ := os.ReadDir(c.Dir); len(left) != 0 {
		t.Fatal("left after RemoveAll:", left)
	}
}

func TestSweep(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	dir := folder(c, "album-1")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "01 A [1].flac"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "02 B [2].flac.tmp"), []byte("half"), 0o644)
	c.Sweep()
	if ents, _ := os.ReadDir(dir); len(ents) != 1 || ents[0].Name() != "01 A [1].flac" {
		t.Fatal(ents)
	}
}

func TestCopyCancelled(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b", "a.flac")
	os.WriteFile(src, make([]byte, 1<<20), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Copy(ctx, src, dst); err == nil {
		t.Fatal("copied after the cancel")
	}
	if left, _ := os.ReadDir(filepath.Dir(dst)); len(left) != 0 {
		t.Fatal("left behind:", left)
	}
	if err := Copy(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
}
