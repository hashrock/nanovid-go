package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Swift 版（Codable）が書く形。キーは .sortedKeys の順。
const swiftClips = `{
  "canvas": {"backgroundColor": {"a": 1, "b": 0, "g": 0, "r": 0}, "fps": 30, "height": 1080, "width": 1920},
  "formatVersion": 1, "name": "t", "outputRange": {"start": 1, "end": 3},
  "assets": [{"displayName": "a.mp4", "duration": 4, "hasAudio": true, "hasVideo": true,
    "id": "A1", "kind": "video", "naturalSize": [1280, 720], "path": "media/a.mp4", "bookmark": "AAEC"}],
  "textTemplates": [],
  "tracks": [{"clips": [
      {"content": {"media": {"assetID": "A1", "sourceStart": 0.5}}, "duration": 2, "fade": {"inDuration": 0.5, "outDuration": 0},
       "id": "C1", "name": "a", "opacity": 0.8, "start": 0, "transform": {"position": [0.1, -0.2], "rotation": 0, "scale": 0.5}, "volume": 1},
      {"content": {"text": {"_0": {"props": {"text": {"string": {"_0": "やあ"}}}, "templateID": "T1"}}},
       "duration": 1, "fade": {"inDuration": 0, "outDuration": 0}, "id": "C2", "name": "t", "opacity": 1, "start": 2,
       "transform": {"position": [0, 0], "rotation": 0, "scale": 1}, "volume": 1}
    ], "id": "K1", "isHidden": false, "isLocked": false, "isMuted": false, "kind": "video", "name": "v"}]
}`

func TestDecodeSwiftShape(t *testing.T) {
	p, err := Decode([]byte(swiftClips))
	if err != nil {
		t.Fatal(err)
	}
	c := p.Tracks[0].Clips
	if m := c[0].Content.Media; m == nil || m.AssetID != "A1" || m.SourceStart != 0.5 {
		t.Fatalf("media: %+v", c[0].Content)
	}
	if c[0].Transform.Position != (Point{0.1, -0.2}) || c[0].Transform.Scale != 0.5 {
		t.Fatalf("transform: %+v", c[0].Transform)
	}
	if ti := c[1].Content.Text; ti == nil || ti.TemplateID != "T1" || ti.Props["text"].String != "やあ" {
		t.Fatalf("text: %+v", c[1].Content)
	}
	if string(p.Assets[0].Bookmark) != "\x00\x01\x02" || *p.Assets[0].NaturalSize != (Size{1280, 720}) {
		t.Fatalf("asset: %+v", p.Assets[0])
	}
	if p.OutputStart() != 1 || p.OutputEnd() != 3 || p.Duration() != 2 {
		t.Fatalf("range: %v %v", p.OutputStart(), p.OutputEnd())
	}
}

func TestRoundTrip(t *testing.T) {
	p := Starter()
	p.Tracks[0].Clips = append(p.Tracks[0].Clips, Clip{ID: NewID(), Start: 0, Duration: 1, Transform: Identity, Opacity: 1, Volume: 1,
		Content: ClipContent{Text: &TextInstance{TemplateID: p.TextTemplates[0].ID, Props: map[string]PropValue{
			"text": StringValue("x"), "n": NumberValue(2), "c": ColorValue(White), "p": PointValue(Point{1, 2}), "b": BoolValue(true)}}}})
	data, err := Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	q, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, q) {
		t.Fatalf("往復で変わった\n%s", data)
	}
}

func TestDefaultsWhenKeysMissing(t *testing.T) {
	var c Clip
	if err := json.Unmarshal([]byte(`{"start":0,"duration":1,"content":{"media":{"assetID":"x","sourceStart":0}}}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Opacity != 1 || c.Volume != 1 || c.Transform.Scale != 1 {
		t.Fatalf("既定値: %+v", c)
	}
}

func TestFade(t *testing.T) {
	f := Fade{In: 1, Out: 1}
	for _, tc := range []struct{ t, want float64 }{{0, 0}, {0.5, 0.5}, {1, 1}, {2, 1}, {3.5, 0.5}, {4, 0}} {
		if got := f.Factor(tc.t, 4); got != tc.want {
			t.Errorf("Factor(%v) = %v, want %v", tc.t, got, tc.want)
		}
	}
	if got := (Fade{In: 3, Out: 1}).Clamped(2); got != (Fade{1.5, 0.5}) {
		t.Errorf("Clamped = %+v", got)
	}
}

func TestCropKeepsFades(t *testing.T) {
	p := Project{Canvas: DefaultCanvas(), OutputRange: &OutputRange{Start: 1, End: 3}, Tracks: []Track{{Kind: TrackVideo, Clips: []Clip{
		{Start: 0, Duration: 4, Content: ClipContent{Media: &MediaRef{AssetID: "a"}}},
		{Start: 0, Duration: 4, Fade: Fade{In: 2}, Content: ClipContent{Media: &MediaRef{AssetID: "a"}}},
		{Start: 3.5, Duration: 1, Content: ClipContent{Media: &MediaRef{AssetID: "a"}}},
	}}}}
	c := p.CroppedToOutputRange().Tracks[0].Clips
	if len(c) != 2 {
		t.Fatalf("範囲外が残った: %d", len(c))
	}
	if c[0].Start != 1 || c[0].Duration != 2 || c[0].Content.Media.SourceStart != 1 {
		t.Errorf("切り方: %+v", c[0])
	}
	// フェードの最中は頭を切らない。
	if c[1].Start != 0 || c[1].Fade.In != 2 || c[1].Duration != 3 {
		t.Errorf("フェード中を切った: %+v", c[1])
	}
}

func TestLayouts(t *testing.T) {
	canvas := Size{1920, 1080}
	r := MediaRect(Size{1280, 720}, Transform{Scale: 0.5, Position: Point{0.25, 0}}, canvas)
	if r != (Rect{960 + 480 - 480, 540 - 270, 960, 540}) {
		t.Errorf("MediaRect = %+v", r)
	}
	o := OverlayRect(Rect{100, 100, 200, 50}, Transform{Scale: 2}, canvas)
	if o != (Rect{960 + 2*(100-960), 540 + 2*(100-540), 400, 100}) {
		t.Errorf("OverlayRect = %+v", o)
	}
	f := RelFrame{X: 0.5, Y: 0.88, Width: 0.86, Height: 0.12, Anchor: AnchorBottom}
	if got := f.Rect(canvas, 60); got.MaxY() != 0.88*1080 || got.MidX() != 960 {
		t.Errorf("RelFrame.Rect = %+v", got)
	}
}
