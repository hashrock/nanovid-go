package editor

import (
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// fixture: 映像トラックに 0–4（素材 10 秒の 2 秒目から）、音声トラックに 0–6、テキストトラックに 1–3。
func fixture() *Store {
	p := model.Starter()
	v := model.Asset{ID: "V", Path: "/v.mp4", DisplayName: "v", Kind: model.AssetVideo, Duration: 10, HasVideo: true}
	a := model.Asset{ID: "A", Path: "/a.wav", DisplayName: "a", Kind: model.AssetAudio, Duration: 30, HasAudio: true}
	p.Assets = []model.Asset{v, a}
	p.Tracks[0].Clips = []model.Clip{model.NewClipDefaults(model.Clip{ID: "c1", Name: "映像", Start: 0, Duration: 4,
		Fade:    model.Fade{In: 0.5, Out: 0.5},
		Content: model.ClipContent{Media: &model.MediaRef{AssetID: "V", SourceStart: 2}}})}
	p.Tracks[1].Clips = []model.Clip{model.NewClipDefaults(model.Clip{ID: "t1", Name: "字幕", Start: 1, Duration: 2,
		Content: model.ClipContent{Text: &model.TextInstance{TemplateID: p.TextTemplates[0].ID, Props: map[string]model.PropValue{"text": model.StringValue("こんにちは")}}}})}
	p.Tracks[2].Clips = []model.Clip{model.NewClipDefaults(model.Clip{ID: "a1", Name: "声", Start: 0, Duration: 6,
		Content: model.ClipContent{Media: &model.MediaRef{AssetID: "A"}}})}
	return New(p, "/", "/x.nanovid")
}

func TestUndoRedoAndCoalesce(t *testing.T) {
	s := fixture()
	calls := 0
	s.Changed = func() { calls++ }
	s.UpdateClip("c1", "drag", func(c *model.Clip) { c.Opacity = 0.5 })
	s.UpdateClip("c1", "drag", func(c *model.Clip) { c.Opacity = 0.2 })
	s.EndCoalescing()
	s.UpdateClip("c1", "", func(c *model.Clip) { c.Volume = 0 })
	if s.Clip("c1").Opacity != 0.2 || s.Clip("c1").Volume != 0 || calls != 3 {
		t.Fatalf("書き換え: %+v calls=%d", *s.Clip("c1"), calls)
	}
	s.Undo()
	if s.Clip("c1").Volume != 1 || s.Clip("c1").Opacity != 0.2 {
		t.Errorf("1 回戻す: %+v", *s.Clip("c1"))
	}
	s.Undo() // ドラッグ 2 回ぶんがまとめて戻る
	if s.Clip("c1").Opacity != 1 || s.CanUndo() {
		t.Errorf("ドラッグを戻す: %+v canUndo=%v", *s.Clip("c1"), s.CanUndo())
	}
	s.Redo()
	s.Redo()
	if s.Clip("c1").Volume != 0 || s.CanRedo() {
		t.Errorf("やり直し: %+v", *s.Clip("c1"))
	}
}

func TestHistoryIsIndependent(t *testing.T) {
	s := fixture()
	s.Select("t1", false)
	s.SetTextProp("text", model.StringValue("A"), "")
	s.SetTextProp("text", model.StringValue("B"), "")
	s.Undo()
	if got := s.Clip("t1").Content.Text.Props["text"].String; got != "A" {
		t.Errorf("履歴が書き換えと同じ map を指している: %q", got)
	}
}

func TestSplit(t *testing.T) {
	s := fixture()
	s.Playhead = 1.5
	s.Select("c1", false)
	s.SplitAtPlayhead()
	cl := s.Project.Tracks[0].Clips
	if len(cl) != 2 || !near(cl[0].Duration, 1.5) || !near(cl[1].Start, 1.5) || !near(cl[1].Content.Media.SourceStart, 3.5) {
		t.Fatalf("分割: %+v", cl)
	}
	if cl[0].Fade.Out != 0 || cl[1].Fade.In != 0 || cl[0].Fade.In != 0.5 || cl[1].Fade.Out != 0.5 {
		t.Errorf("フェード: %+v %+v", cl[0].Fade, cl[1].Fade)
	}
	if cl[0].Content.Media == cl[1].Content.Media {
		t.Error("分けたクリップが素材の参照を共有している")
	}
	if len(s.Project.Tracks[2].Clips) != 1 {
		t.Error("選んでいないクリップまで切った")
	}
	if !s.Selected[cl[1].ID] || len(s.Selected) != 1 {
		t.Errorf("右半分が選ばれていない: %v", s.Selected)
	}
	// 選択なしなら全トラック
	s.ClearSelection()
	s.Playhead = 2
	s.SplitAtPlayhead()
	if len(s.Project.Tracks[1].Clips) != 2 || len(s.Project.Tracks[2].Clips) != 2 {
		t.Errorf("全トラックで切れていない")
	}
}

func TestExtractKeepsSync(t *testing.T) {
	s := fixture()
	s.Extract([]model.Range{{Start: 1, End: 2}})
	v := s.Project.Tracks[0].Clips
	if len(v) != 2 || !near(v[0].Duration, 1) || !near(v[1].Start, 1) || !near(v[1].Duration, 2) || !near(v[1].Content.Media.SourceStart, 4) {
		t.Fatalf("映像: %+v", v)
	}
	// テキスト 1–3 は 1–2 を抜かれて頭が無くなり 1–2 に
	tx := s.Project.Tracks[1].Clips
	if len(tx) != 1 || !near(tx[0].Start, 1) || !near(tx[0].Duration, 1) {
		t.Errorf("テキスト: %+v", tx)
	}
	a := s.Project.Tracks[2].Clips
	if len(a) != 2 || !near(a[1].Content.Media.SourceStart, 2) || !near(a[0].End()+a[1].Duration, 5) {
		t.Errorf("音: %+v", a)
	}
	s.Undo()
	if len(s.Project.Tracks[0].Clips) != 1 {
		t.Error("1 回で戻らない")
	}
	// ロックしたトラックは触らない
	s.UpdateTrack(s.Project.Tracks[2].ID, func(t *model.Track) { t.IsLocked = true })
	s.Extract([]model.Range{{Start: 0, End: 1}})
	if !near(s.Project.Tracks[2].Clips[0].Duration, 6) {
		t.Error("ロックしたトラックを切った")
	}
}

func TestRippleDelete(t *testing.T) {
	s := fixture()
	s.Select("t1", false)
	s.RippleDeleteSelection()
	if len(s.Project.Tracks[1].Clips) != 0 {
		t.Fatal("消えていない")
	}
	// 1–3 が抜けて、0–4 の映像は「範囲の後ろ」ではないので動かない（重なっているものはそのまま）
	if !near(s.Project.Tracks[0].Clips[0].Start, 0) {
		t.Error("映像が動いた")
	}
}

func TestMoveAndTrim(t *testing.T) {
	s := fixture()
	order := []string{s.Project.Tracks[0].ID, s.Project.Tracks[1].ID, s.Project.Tracks[2].ID}
	// 映像を音声トラックへは動かせない（時間だけ動く）
	s.MoveClips(map[string]bool{"c1": true}, 1, 2, order, "")
	if !near(s.Clip("c1").Start, 1) {
		t.Fatal("時間が動いていない")
	}
	if ti, _ := s.Locate("c1"); ti != 0 {
		t.Error("映像が音声トラックに入った")
	}
	s.MoveClips(map[string]bool{"c1": true}, 0, 1, order, "")
	if ti, _ := s.Locate("c1"); ti != 1 {
		t.Error("映像トラック間で動かない")
	}
	// 0 より手前へは出ない
	s.MoveClips(map[string]bool{"c1": true}, -5, 0, order, "")
	if !near(s.Clip("c1").Start, 0) {
		t.Errorf("手前に出た: %v", s.Clip("c1").Start)
	}
	// 頭のトリムは素材の頭（2 秒戻すまで）で止まる
	s.TrimLeft("a1", 1, "")
	s.TrimLeft("c1", -10, "")
	if c := s.Clip("c1"); !near(c.Start, 0) || !near(c.Content.Media.SourceStart, 2) {
		t.Errorf("頭のトリム（0 で止まる）: %+v", *c)
	}
	s.MoveClips(map[string]bool{"c1": true}, 5, 0, order, "")
	s.TrimLeft("c1", 0, "")
	if c := s.Clip("c1"); !near(c.Start, 3) || !near(c.Content.Media.SourceStart, 0) || !near(c.Duration, 6) {
		t.Errorf("頭のトリム（素材の頭で止まる）: %+v", *c)
	}
	// 尻は素材の残り（10 秒）まで
	s.TrimRight("c1", 100, "")
	if c := s.Clip("c1"); !near(c.Duration, 10) {
		t.Errorf("尻のトリム: %+v", *c)
	}
	if a := s.Clip("a1"); !near(a.Start, 1) || !near(a.Content.Media.SourceStart, 1) {
		t.Errorf("音の頭のトリム: %+v", *a)
	}
}

func TestOutputRange(t *testing.T) {
	s := fixture()
	s.SetOutputStart(1.01, "")
	s.SetOutputEnd(5, "")
	r := s.Project.OutputRange
	if r == nil || !near(r.Start, 1) || !near(r.End, 5) {
		t.Fatalf("範囲: %+v", r)
	}
	s.SetOutputEnd(0, "")
	if !near(s.Project.OutputRange.End, 1+1.0/30) {
		t.Errorf("1 コマは残す: %+v", s.Project.OutputRange)
	}
	s.ResetOutputRange()
	if s.Project.OutputRange != nil {
		t.Error("戻らない")
	}
}

func TestSilence(t *testing.T) {
	// 0–1 秒無音、1–2 声、2–2.6 無音、2.6–3 声、3–3.2 無音（短い）、3.2–4 声、4–5 無音
	var rms []float32
	level := func(sec float64, v float32) {
		for range int(math.Round(sec / 0.01)) {
			rms = append(rms, v)
		}
	}
	level(1, 0.001)
	level(1, 0.3)
	level(0.6, 0.001)
	level(0.4, 0.3)
	level(0.2, 0.001)
	level(0.8, 0.3)
	level(1, 0.001)
	got := SilentRanges(Levels{Window: 0.01, RMS: rms}, Standard)
	// 頭の無音は手前に声が無いので頭側の余白を残さない（尻も同じ）。声に接する側には残す。
	want := []model.Range{{Start: 0, End: 0.85}, {Start: 2.15, End: 2.45}, {Start: 4.15, End: 5}}
	if len(got) != len(want) {
		t.Fatalf("無音: %v", got)
	}
	for i := range want {
		if !near(got[i].Start, want[i].Start) || !near(got[i].End, want[i].End) {
			t.Errorf("無音 %d: %v（期待 %v）", i, got[i], want[i])
		}
	}
	s := fixture()
	s.SetOutputEnd(4.5, "")
	cuts := SilenceCuts(Levels{Window: 0.01, RMS: rms}, Standard, &s.Project)
	if last := cuts[len(cuts)-1]; !near(last.End, 4.5) {
		t.Errorf("書き出す範囲の外まで抜く: %v", cuts)
	}
	if !near(cuts[1].Start, s.Project.Canvas.Snap(2.15)) {
		t.Errorf("コマ境界にそろっていない: %v", cuts)
	}
}

func TestSubtitles(t *testing.T) {
	s := fixture()
	s.Select("t1", false)
	s.SetTextProp("text", model.StringValue("  1 行目 \n\n<2 行目> & "), "")
	s.SetOutputStart(1.5, "")
	cues := Cues(&s.Project)
	if len(cues) != 1 || !near(cues[0].Start, 0) || !near(cues[0].End, 1.5) || cues[0].Text != "1 行目\n<2 行目> &" {
		t.Fatalf("字幕: %+v", cues)
	}
	if got := SRT(cues); got != "1\n00:00:00,000 --> 00:00:01,500\n1 行目\n<2 行目> &\n" {
		t.Errorf("SRT: %q", got)
	}
	if got := VTT(cues); got != "WEBVTT\n\n00:00:00.000 --> 00:00:01.500\n1 行目\n&lt;2 行目&gt; &amp;\n" {
		t.Errorf("VTT: %q", got)
	}
	s.UpdateTrack(s.Project.Tracks[1].ID, func(t *model.Track) { t.IsHidden = true })
	if len(Cues(&s.Project)) != 0 {
		t.Error("隠したトラックの字幕を出した")
	}
}

func TestTemplateRename(t *testing.T) {
	s := fixture()
	tmpl := s.Project.TextTemplates[0].Clone()
	if tmpl.PropDef("text") == nil {
		t.Skip("字幕テンプレートに text が無い")
	}
	tmpl.PropDef("text").Key = "body"
	s.UpsertTemplate(tmpl)
	c := s.Clip("t1")
	if v := c.Content.Text.Props["body"].String; v != "こんにちは" {
		t.Errorf("上書き値が新しい key に移っていない: %+v", c.Content.Text.Props)
	}
	got := s.Project.TextTemplates[0]
	for _, n := range got.Nodes {
		if n.Kind.Text != nil && n.Kind.Text.Text.Prop == "text" {
			t.Error("ノードの参照が古い key のまま")
		}
	}
	if !s.RemoveTemplate(s.Project.TextTemplates[1].ID) || s.RemoveTemplate(got.ID) {
		t.Error("使っていないものは消え、使っているものは消えない")
	}
	d := got.Duplicated("コピー")
	if d.ID == got.ID || d.Nodes[0].ID == got.Nodes[0].ID {
		t.Error("複製の ID が振り直されていない")
	}
}

func TestSaveLoad(t *testing.T) {
	s := fixture()
	s.Path = filepath.Join(t.TempDir(), "x.nanovid")
	s.Select("c1", false)
	s.Playhead = 1
	s.SplitAtPlayhead()
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	p, _, err := model.Load(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tracks[0].Clips) != 2 || !near(p.Tracks[0].Clips[1].Content.Media.SourceStart, 3) || s.Dirty {
		t.Errorf("保存したものと違う: %+v", p.Tracks[0].Clips)
	}
}

func TestProbe(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無い")
	}
	dir := t.TempDir()
	if err := sample.Make(filepath.Join(dir, "s.nanovid")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(a model.Asset) bool{
		"landscape.mp4": func(a model.Asset) bool {
			return a.Kind == model.AssetVideo && a.HasAudio && near(a.Duration, 8) && a.NaturalSize.W == 1280
		},
		"portrait.mp4": func(a model.Asset) bool { return a.Kind == model.AssetVideo && a.NaturalSize.H == 1280 },
		"badge.png":    func(a model.Asset) bool { return a.Kind == model.AssetImage && a.NaturalSize.W > 0 },
		"tone.wav":     func(a model.Asset) bool { return a.Kind == model.AssetAudio && near(a.Duration, 10) },
	}
	for name, ok := range cases {
		a, err := Probe(filepath.Join(dir, "media", name))
		if err != nil || !ok(a) {
			t.Errorf("%s: %+v %v", name, a, err)
		}
	}
	if _, err := Probe(filepath.Join(dir, "s.nanovid", "project.json")); err == nil || !strings.Contains(err.Error(), "読めない") {
		t.Errorf("JSON を素材として読んだ: %v", err)
	}
	s := fixture()
	a, _ := Probe(filepath.Join(dir, "media", "tone.wav"))
	got := s.AddAssets([]model.Asset{a, a})
	if len(s.Project.Assets) != 3 || len(got) != 2 {
		t.Errorf("同じ素材を二重に登録した: %d", len(s.Project.Assets))
	}
	ids := s.AppendAtEnd(got[:1])
	if c := s.Clip(ids[0]); c == nil || !near(c.Start, 6) {
		t.Errorf("音声トラックの末尾に置かれていない: %+v", c)
	}
}

func TestCopyPaste(t *testing.T) {
	s := fixture()
	s.Select("c1", false)
	s.Select("t1", true)
	text := s.CopyText()
	other := New(model.Starter(), "/", "/y.nanovid")
	other.Playhead = 10
	other.Paste(ParsePayload(text))
	v, tx := other.Project.Tracks[0].Clips, other.Project.Tracks[1].Clips
	if len(v) != 1 || len(tx) != 1 || !near(v[0].Start, 10) || !near(tx[0].Start, 11) {
		t.Fatalf("貼り付け: %+v %+v", v, tx)
	}
	if other.Project.Asset("V") == nil || other.Project.Template(tx[0].Content.Text.TemplateID) == nil {
		t.Error("素材かテンプレートを運んでいない")
	}
	if ParsePayload("ただの文字") != nil {
		t.Error("ただの文字を貼った")
	}
}
