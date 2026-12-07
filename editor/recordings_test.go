package editor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashrock/nanovid-go/model"
)

func TestRecordings(t *testing.T) {
	dir := t.TempDir()
	s := New(model.Starter(), dir, "")
	if _, err := s.RecordingPath(time.Now()); err != ErrNeedPackage {
		t.Errorf("保存していなければ置き場が無い: %v", err)
	}
	s.Path = filepath.Join(dir, "a.nanovid")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	p, err := s.RecordingPath(at)
	if err != nil || p != filepath.Join(s.Path, "Recordings", "rec-20261207-120000.wav") {
		t.Fatalf("%s %v", p, err)
	}
	os.WriteFile(p, []byte("RIFF"), 0o644)
	if p2, _ := s.RecordingPath(at); filepath.Base(p2) != "rec-20261207-120000 2.wav" {
		t.Errorf("同じ時刻なら番号を付ける: %s", p2)
	}

	tracks := len(s.Project.Tracks)
	id := s.PlaceRecording(model.Asset{ID: model.NewID(), Path: p, Kind: model.AssetAudio, HasAudio: true, Duration: 2, DisplayName: "rec"}, 1.5)
	c := s.Clip(id)
	if c == nil || c.Start != 1.5 {
		t.Fatalf("録り始めた時刻に置く: %+v", c)
	}
	if len(s.Project.Tracks) < tracks {
		t.Error("トラック")
	}
	recs := s.Recordings(nil)
	if len(recs) != 1 {
		t.Fatalf("録音を見分ける: %d", len(recs))
	}
	out := t.TempDir()
	os.WriteFile(filepath.Join(out, filepath.Base(p)), []byte("old"), 0o644)
	written, err := s.ExportRecordings(nil, out)
	if err != nil || len(written) != 1 || filepath.Base(written[0]) != "rec-20261207-120000 2.wav" {
		t.Fatalf("上書きせず番号を付ける: %v %v", written, err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, filepath.Base(p))); string(b) != "old" {
		t.Error("前からあったファイルを消した")
	}
}
