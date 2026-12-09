package studio

import (
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/check"
	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/preview"
)

var cli string // 書き出し役（go build した CLI）

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nanovid-studio")
	cli = filepath.Join(dir, "nanovid")
	if out, err := exec.Command("go", "build", "-o", cli, "github.com/hashrock/nanovid-go/cmd/nanovid").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func sampleStudio(t *testing.T) (*Studio, *ui.Tester) {
	t.Helper()
	return sampleStudioWith(t, nil)
}

// sampleStudioWith は opt で設定を足したスタジオ（録音・書き起こしの偽物など）。
func sampleStudioWith(t *testing.T, opt func(*Options)) (*Studio, *ui.Tester) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無い")
	}
	path := filepath.Join(t.TempDir(), "sample.nanovid")
	if err := sample.Make(path); err != nil {
		t.Fatal(err)
	}
	p, base, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Mute: true, PreviewWidth: 480, RebuildDelay: time.Millisecond, ExportCommand: []string{cli}, Preview: preview.Options{NoStill: true}, ShowPanels: true}
	if opt != nil {
		opt(&o)
	}
	st := New(editor.New(p, base, path), o)
	tt := ui.NewTester(st.View, 1440, 900)
	waitPreview(t, st, tt)
	return st, tt
}

// waitPreview はプレビューの作り直しが済むまで進める。
func waitPreview(t *testing.T, st *Studio, tt *ui.Tester) {
	t.Helper()
	for range 200 {
		tt.Advance(20 * time.Millisecond)
		if p := st.prev.Peek(); p != nil && st.builtVersion == st.St.Version && st.cancelBuild == nil {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(20 * time.Millisecond)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("プレビューができない: %q", st.previewErr.Peek())
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// laneY はタイムラインのレーン i の真ん中の y（ウィンドウ上）。
func laneY(tt *ui.Tester, i int) (x0, y float32) {
	r, ok := tt.Find("タイムラインのクリップ")
	if !ok {
		panic("タイムラインが無い")
	}
	return r.X, r.Y + rulerH + float32(i)*rowH + rowH/2
}

func TestStudioEditing(t *testing.T) {
	st, tt := sampleStudio(t)
	S := st.St
	if !tt.HasText("プロジェクト") {
		t.Fatalf("何も選ばないとプロジェクトの設定: %q", tt.Texts())
	}
	// レーンの順: テロップ, 重ね, 映像 1, 音声 1（映像は前面が上）
	x0, y := laneY(tt, 2)
	zoom := float32(st.zoom.Peek())
	tt.ClickAt(ui.Point{X: x0 + 2*zoom, Y: y})
	tt.Advance(20 * time.Millisecond)
	if len(S.Selected) != 1 || S.Clip(S.SelectedIDs()[0]).Name != "横長" {
		t.Fatalf("クリックで選べない: %v", S.SelectedIDs())
	}
	if !tt.HasText("映像・landscape") {
		t.Errorf("インスペクタがクリップにならない: %q", tt.Texts())
	}

	// ルーラーで再生ヘッドを 1 秒へ、S で分割
	_, ry := laneY(tt, 0)
	tt.ClickAt(ui.Point{X: x0 + 1*zoom, Y: ry - rowH/2 - rulerH/2})
	if !near(S.Playhead, 1) {
		t.Fatalf("ルーラーで再生ヘッドが動かない: %v", S.Playhead)
	}
	tt.Key(0, ui.KeyS)
	if n := len(S.Project.Tracks[0].Clips); n != 3 {
		t.Fatalf("分割できない: %d 本", n)
	}
	waitPreview(t, st, tt)
	if f := st.prev.Peek().Current(); f != 30 {
		t.Errorf("作り直したプレビューが再生ヘッドのコマにいない: %d", f)
	}

	// 縦長（4–6 秒）を 1 秒右へドラッグ、⌘Z で戻す
	tt.Drag(ui.Point{X: x0 + 5*zoom, Y: y}, ui.Point{X: x0 + 6*zoom, Y: y})
	var portrait *model.Clip
	for i := range S.Project.Tracks[0].Clips {
		if S.Project.Tracks[0].Clips[i].Name == "縦長" {
			portrait = &S.Project.Tracks[0].Clips[i]
		}
	}
	if portrait == nil || !near(portrait.Start, 5) {
		t.Fatalf("ドラッグで動かない: %+v", portrait)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	for _, c := range S.Project.Tracks[0].Clips {
		if c.Name == "縦長" && !near(c.Start, 4) {
			t.Errorf("取り消しで戻らない: %v", c.Start)
		}
	}

	// 右端をドラッグで縮める（横長の後半 1–4 秒 → 1–3 秒）
	tt.Drag(ui.Point{X: x0 + 4*zoom - 2, Y: y}, ui.Point{X: x0 + 3*zoom, Y: y})
	if c := S.Project.Tracks[0].Clips[1]; !near(c.End(), 3) {
		t.Errorf("右端のトリム: %v–%v", c.Start, c.End())
	}

	// 何も無い所から囲んで選ぶ（テロップと重ねの 0.2–1.2 秒）
	_, y0 := laneY(tt, 0)
	_, y1 := laneY(tt, 1)
	S.ClearSelection()
	tt.Drag(ui.Point{X: x0 + 0.2*zoom, Y: y0 - rowH/2 + 2}, ui.Point{X: x0 + 1.2*zoom, Y: y1})
	if n := len(S.Selected); n != 2 {
		t.Errorf("囲んで選ぶ: %d 本（期待は字幕とバッジの 2 本） %v", n, S.SelectedIDs())
	}

	// インスペクタはクリップを選ぶと組み変わる
	tt.Key(0, ui.KeyEscape)
	tt.ClickAt(ui.Point{X: x0 + 0.5*zoom, Y: y})
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("フェード（秒）") || !tt.HasText("不透明度") {
		t.Errorf("インスペクタ: %q", tt.Texts())
	}
	if u := check.AppReads(tt.Untracked()); len(u) > 0 {
		t.Errorf("追跡されていない読み取り: %v", u)
	}
}

func TestStudioCopyPasteAndExtract(t *testing.T) {
	st, tt := sampleStudio(t)
	S := st.St
	x0, y := laneY(tt, 2)
	zoom := float32(st.zoom.Peek())
	tt.ClickAt(ui.Point{X: x0 + 2*zoom, Y: y})
	tt.Key(ui.Cmd, ui.KeyC)
	st.SetPlayhead(10)
	tt.Key(ui.Cmd, ui.KeyV)
	if n := len(S.Project.Tracks[0].Clips); n != 3 || !near(S.Project.Tracks[0].Clips[2].Start, 10) {
		t.Fatalf("貼り付け: %+v", S.Project.Tracks[0].Clips)
	}
	tt.Key(ui.Cmd, ui.KeyZ)

	// Q で 1 秒に印、2 秒で W → 全トラックから 1 秒抜ける
	end := S.Project.ContentEnd()
	st.SetPlayhead(1)
	tt.Key(0, ui.KeyQ)
	st.SetPlayhead(2)
	tt.Key(0, ui.KeyW)
	if got := S.Project.ContentEnd(); !near(got, end-1) || !near(S.Playhead, 1) {
		t.Errorf("抜いて詰める: 終わり %v → %v、再生ヘッド %v", end, got, S.Playhead)
	}
}

func TestStudioExportAndSilence(t *testing.T) {
	if testing.Short() {
		t.Skip("書き出しは -short で飛ばす")
	}
	st, tt := sampleStudio(t)
	out := filepath.Join(t.TempDir(), "out.mp4")
	var result error
	finished := false
	st.ExportTo(out, func(err error) { result, finished = err, true })
	for i := 0; i < 3000 && !finished; i++ {
		tt.Advance(10 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	if !finished {
		t.Fatal("書き出しが終わらない")
	}
	// 検査用プロジェクトは読めない素材を 1 本含むので、そう言って終わる
	if result == nil || !strings.Contains(result.Error(), "読めない素材") {
		t.Errorf("読めない素材を言わない: %v", result)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() < 10000 {
		t.Errorf("動画ができていない: %v", err)
	}

	// 無音カット: 音は 0–6 秒鳴り続けるので、頭と尻のフェードぶんしか抜けない
	before := st.St.Project.ContentEnd()
	st.cutSilence(editor.Standard)
	for i := 0; i < 1000 && st.busy.Peek() != ""; i++ {
		tt.Advance(10 * time.Millisecond)
		time.Sleep(2 * time.Millisecond)
	}
	after := st.St.Project.ContentEnd()
	if after > before || before-after > 0.5 {
		t.Errorf("無音カット: %v → %v", before, after)
	}
}

// NANOVID_SHOT に PNG のパスを渡すと、編集画面を描いて書き出す（見た目の確認用）。
// 素材の欄とインスペクタは隠した既定の見た目。NANOVID_SHOT_PANELS=1 なら出して撮る。
func TestStudioScreenshot(t *testing.T) {
	out := os.Getenv("NANOVID_SHOT")
	if out == "" {
		t.Skip("NANOVID_SHOT が無い")
	}
	st, tt := sampleStudioWith(t, func(o *Options) { o.ShowPanels = os.Getenv("NANOVID_SHOT_PANELS") == "1" })
	x0, y := laneY(tt, 0)
	tt.ClickAt(ui.Point{X: x0 + 1*float32(st.zoom.Peek()), Y: y})
	st.SetPlayhead(1.2)
	for range 20 {
		tt.Advance(50 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// 入力欄に文字を打っている間は、S や Delete が編集の操作に取られない。
func TestTypingDoesNotTriggerShortcuts(t *testing.T) {
	st, tt := sampleStudio(t)
	S := st.St
	S.ClearSelection()
	tt.Advance(20 * time.Millisecond)
	if err := tt.Focus("プロジェクトの名前"); err != nil {
		t.Fatal(err)
	}
	n := len(S.Project.Tracks[0].Clips)
	st.SetPlayhead(1)
	tt.Type("sdq")
	tt.Key(0, ui.KeyBackspace)
	if len(S.Project.Tracks[0].Clips) != n || S.ExtractStart != nil {
		t.Error("入力中のキーで編集の操作が走った")
	}
	if !strings.HasSuffix(S.Project.Name, "sd") {
		t.Errorf("名前が打てていない: %q", S.Project.Name)
	}
}

func TestTemplateEditor(t *testing.T) {
	st, tt := sampleStudio(t)
	S := st.St
	tmpl := S.Project.TextTemplates[0]
	st.templates.Edit(tmpl.ID)
	tt.Advance(50 * time.Millisecond)
	if !tt.HasText("レイヤー（上が前面）") {
		t.Fatalf("ダイアログが開かない: %q", tt.Texts())
	}
	if err := tt.Focus("テンプレートの名前"); err != nil {
		t.Fatal(err)
	}
	tt.Type("2")
	if out := os.Getenv("NANOVID_SHOT_TEMPLATE"); out != "" {
		f, _ := os.Create(out)
		png.Encode(f, tt.Image())
		f.Close()
	}
	if err := tt.Click("＋項目を足す"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("＋図形"); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("NANOVID_SHOT_TEMPLATE"); out != "" {
		f, _ := os.Create(out)
		png.Encode(f, tt.Image())
		f.Close()
	}
	if S.Project.Template(tmpl.ID).Name != tmpl.Name {
		t.Error("保存する前にプロジェクトが変わった")
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	got := S.Project.Template(tmpl.ID)
	if got.Name != tmpl.Name+"2" || len(got.Props) != len(tmpl.Props)+1 || len(got.Nodes) != len(tmpl.Nodes)+1 {
		t.Fatalf("保存されていない: %q props %d nodes %d", got.Name, len(got.Props), len(got.Nodes))
	}
	S.Undo()
	if S.Project.Template(tmpl.ID).Name != tmpl.Name {
		t.Error("1 回の取り消しで戻らない")
	}
}

func TestCaptionsTab(t *testing.T) {
	st, tt := sampleStudio(t)
	S := st.St
	if err := tt.Click("字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("00:00.50") || !tt.HasText("00:05.00") {
		t.Fatalf("字幕の一覧: %q", tt.Texts())
	}
	if err := tt.Click("00:02.00"); err != nil {
		t.Fatal(err)
	}
	if !near(S.Playhead, 2) || len(S.Selected) != 1 {
		t.Errorf("時刻を押すとそこへ: %v %v", S.Playhead, S.SelectedIDs())
	}
	id := S.SelectedIDs()[0]
	if err := tt.Focus("字幕の文言"); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("NANOVID_SHOT_CAPTIONS"); out != "" {
		for range 20 {
			tt.Advance(50 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
		f, _ := os.Create(out)
		png.Encode(f, tt.Image())
		f.Close()
	}
	// 最初の行（0.5 秒の字幕）に打つ
	tt.Type("！")
	first := textClips(&S.Project)[0]
	if v := first.Content.Text.Props["text"].String; !strings.HasSuffix(v, "！") {
		t.Errorf("打った文字が入らない: %q", v)
	}
	tt.Type("？")
	S.Undo()
	if v := textClips(&S.Project)[0].Content.Text.Props["text"].String; strings.HasSuffix(v, "！") {
		t.Errorf("続けて打ったぶんが 1 回の取り消しで戻らない: %q", v)
	}
	_ = id
}

func TestTimelineScrollbar(t *testing.T) {
	st, tt := sampleStudio(t)
	st.zoom.Set(400) // 全体が見えないくらい拡大する
	tt.Advance(20 * time.Millisecond)
	r, ok := tt.Find("タイムラインの横スクロール")
	if !ok {
		t.Fatal("横スクロールバーが無い")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W - 4, Y: r.Y + r.H/2})
	tt.Advance(20 * time.Millisecond)
	view, total := st.scrollSpan()
	if got := st.scrollX.Peek(); math.Abs(got-(total-view)) > 0.01 {
		t.Fatalf("右端の溝を押すと終わりまで: scrollX %v, 全体 %v, 見える %v", got, total, view)
	}
	from := ui.Point{X: r.X + r.W - 8, Y: r.Y + r.H/2}
	tt.Drag(from, ui.Point{X: r.X - 50, Y: from.Y})
	tt.Advance(20 * time.Millisecond)
	if got := st.scrollX.Peek(); got != 0 {
		t.Fatalf("つまみを左へ引くと頭まで: %v", got)
	}
}
