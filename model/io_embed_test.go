package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedRoundTrip(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "a.nanovid")
	p := Starter()
	rec := filepath.Join(pkg, "Recordings", "rec-20261207-120000.wav")
	p.Assets = append(p.Assets, Asset{ID: NewID(), Path: rec, Kind: AssetAudio}, Asset{ID: NewID(), Path: "/elsewhere/x.wav", Kind: AssetAudio})
	if err := SaveTo(p, pkg); err != nil {
		t.Fatal(err)
	}
	if p.Assets[len(p.Assets)-2].Path != rec {
		t.Error("保存で手元の素材を書き換えた")
	}
	data, _ := os.ReadFile(filepath.Join(pkg, ProjectFileName))
	raw, _ := Decode(data)
	a := raw.Assets[len(raw.Assets)-2]
	if a.Path != "Recordings/rec-20261207-120000.wav" || a.Embedded == nil || !*a.Embedded {
		t.Errorf("パッケージの中の素材は相対で embedded: %+v", a)
	}
	if b := raw.Assets[len(raw.Assets)-1]; b.Embedded != nil || b.Path != "/elsewhere/x.wav" {
		t.Errorf("外の素材はそのまま: %+v", b)
	}
	// パッケージごと動かしても見つかる
	moved := filepath.Join(dir, "b.nanovid")
	if err := os.Rename(pkg, moved); err != nil {
		t.Fatal(err)
	}
	q, _, err := Load(moved)
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Assets[len(q.Assets)-2].Path; got != filepath.Join(moved, "Recordings", "rec-20261207-120000.wav") {
		t.Errorf("動かした先を指す: %s", got)
	}
}
