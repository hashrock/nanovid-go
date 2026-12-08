package model

import (
	"strings"
	"testing"
)

// Swift 版は一覧と表を省けない値として読むので、空でも null で書かない。
func TestEncodeWritesEmptyNotNull(t *testing.T) {
	p := Project{Canvas: Canvas{Width: 1920, Height: 1080, FPS: 30},
		Tracks:        []Track{{ID: "t", Kind: TrackVideo, Clips: []Clip{{ID: "c", Duration: 1, Content: ClipContent{Text: &TextInstance{TemplateID: "x"}}}}}, {ID: "u", Kind: TrackAudio}},
		TextTemplates: []TextTemplate{{ID: "x"}},
	}
	b, err := Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	// outputRange は Swift でも省ける値（Optional）なので null でよい。
	if strings.Contains(strings.ReplaceAll(string(b), `"outputRange": null`, ""), "null") {
		t.Fatalf("null を書いた:\n%s", b)
	}
	if p.Tracks[0].Clips[0].Content.Text.Props != nil || p.Tracks[1].Clips != nil {
		t.Fatal("渡したプロジェクトを書き換えた")
	}
}
