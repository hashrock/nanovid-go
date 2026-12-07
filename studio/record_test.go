package studio

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/macav"
	"github.com/hashrock/nanovid-go/model"
)

// fakeRecorder は録音の偽物。止めると src（素材の WAV）を録ったファイルとして写す。
type fakeRecorder struct {
	src     string
	allowed bool
	level   func(float64)
}

func (f *fakeRecorder) Access(context.Context) (bool, error) { return f.allowed, nil }
func (f *fakeRecorder) Start(path string, level func(float64)) (macav.Recording, error) {
	f.level = level
	return &fakeRecording{src: f.src, dst: path}, nil
}

type fakeRecording struct{ src, dst string }

func (r *fakeRecording) Stop() (float64, error) {
	in, err := os.Open(r.src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.Create(r.dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return 1, err
}
func (r *fakeRecording) Close() error { return nil }

func pump(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRecording(t *testing.T) {
	rec := &fakeRecorder{allowed: true}
	st, tt := sampleStudioWith(t, func(o *Options) { o.Recorder = rec })
	S := st.St
	for _, a := range S.Project.Assets {
		if a.Kind == model.AssetAudio {
			rec.src = a.Resolve(S.Base)
		}
	}
	st.SetPlayhead(2)
	assets, tracks := len(S.Project.Assets), len(S.Project.Tracks)
	if err := tt.Click("● 録音"); err != nil {
		t.Fatal(err)
	}
	pump(tt, 10)
	if !st.Recording() {
		t.Fatal("録音が始まらない")
	}
	rec.level(0.5)
	pump(tt, 3)
	if st.rec.level.Peek() != 0.5 || !tt.HasText("■ 止める") {
		t.Errorf("音量のメーターと止めるボタン: %v", st.rec.level.Peek())
	}
	if err := tt.Click("■ 止める"); err != nil {
		t.Fatal(err)
	}
	pump(tt, 5)
	if st.Recording() || len(S.Project.Assets) != assets+1 {
		t.Fatalf("止めたら素材に足す: %d", len(S.Project.Assets))
	}
	a := S.Project.Assets[assets]
	if !strings.HasPrefix(a.Path, filepath.Join(S.Path, "Recordings", "rec-")) || !S.IsRecording(a) {
		t.Errorf("プロジェクトの Recordings/ に置く: %s", a.Path)
	}
	ids := S.SelectedIDs()
	if len(ids) != 1 || S.Clip(ids[0]).Start != 2 || len(S.Project.Tracks) != tracks {
		t.Errorf("録り始めた所に、今ある音声トラックへ置いて選ぶ: %v", ids)
	}
	if !tt.HasText("書き出す…") {
		t.Error("録音には書き出すボタンがある")
	}
	// 許されていなければ始めない
	rec.allowed = false
	tt.Click("● 録音")
	pump(tt, 10)
	if st.Recording() || !strings.Contains(S.Message, "マイク") {
		t.Errorf("許されていなければ伝える: %q", S.Message)
	}
}

func TestRecordingHiddenWithoutRecorder(t *testing.T) {
	_, tt := sampleStudio(t)
	if tt.HasText("● 録音") {
		t.Error("録音の部品が無ければ（Linux など）ボタンを出さない")
	}
}

// fakeTranscriber は書き起こしの偽物。渡された音の長さを数え、決まった語を返す。
type fakeTranscriber struct {
	installed bool
	installs  int
	fed       int
}

func (f *fakeTranscriber) Locales(context.Context) ([]string, error) { return []string{"ja-JP"}, nil }
func (f *fakeTranscriber) ModelInstalled(context.Context, string) (bool, error) {
	return f.installed, nil
}
func (f *fakeTranscriber) InstallModel(_ context.Context, _ string, progress func(float64)) error {
	f.installs++
	progress(1)
	f.installed = true
	return nil
}
func (f *fakeTranscriber) Begin(context.Context, string) (macav.Session, error) {
	return &fakeSession{f: f}, nil
}

type fakeSession struct{ f *fakeTranscriber }

func (s *fakeSession) Feed(samples []float32, at float64) error {
	s.f.fed += len(samples)
	return nil
}
func (s *fakeSession) Finish(context.Context) ([]macav.Word, error) {
	return []macav.Word{{Text: "こんにちは。", Start: 0.5, End: 1.2}, {Text: "二つ目", Start: 2, End: 2.8}}, nil
}
func (s *fakeSession) Close() error { return nil }

type confirmHost struct {
	Host
	asked int
	yes   bool
}

func (h *confirmHost) Confirm(string, string, string) bool { h.asked++; return h.yes }

func TestAutoSubtitles(t *testing.T) {
	tr := &fakeTranscriber{}
	h := &confirmHost{}
	st, tt := sampleStudioWith(t, func(o *Options) { o.Transcriber = tr; o.Host = h })
	S := st.St
	tracks := len(S.Project.Tracks)
	tmpl := S.Project.TextTemplates[0].ID

	wait := func(done *bool) {
		for range 300 {
			pump(tt, 1)
			if *done {
				return
			}
		}
		t.Fatal("終わらない")
	}
	// モデルが無く、取り寄せを断ったら何もしない
	var fin bool
	var n int
	var err error
	st.GenerateSubtitles("ja-JP", tmpl, func(k int, e error) { n, err, fin = k, e, true })
	wait(&fin)
	if h.asked != 1 || tr.installs != 0 || n != 0 || err != nil || len(S.Project.Tracks) != tracks {
		t.Fatalf("断ったら何もしない: asked=%d installs=%d n=%d err=%v", h.asked, tr.installs, n, err)
	}
	// 認めたら取り寄せて作る
	h.yes, fin = true, false
	st.GenerateSubtitles("ja-JP", tmpl, func(k int, e error) { n, err, fin = k, e, true })
	wait(&fin)
	if err != nil || tr.installs != 1 || n != 2 || len(S.Project.Tracks) != tracks+1 {
		t.Fatalf("取り寄せて 2 枚置く: installs=%d n=%d err=%v", tr.installs, n, err)
	}
	if tr.fed != 6*macav.SampleRate {
		t.Errorf("書き出す範囲の 6 秒ぶんを渡す: %d", tr.fed)
	}
	got := S.Project.Tracks[len(S.Project.Tracks)-1]
	if got.Name != "字幕（自動）" || got.Clips[0].Content.Text.Props["text"].String != "こんにちは。" {
		t.Errorf("%s %+v", got.Name, got.Clips[0].Content.Text.Props)
	}
	// 2 回目は尋ねない
	fin = false
	st.GenerateSubtitles("ja-JP", tmpl, func(k int, e error) { n, err, fin = k, e, true })
	wait(&fin)
	if h.asked != 2 || S.Project.Tracks[len(S.Project.Tracks)-1].Name != "字幕（自動） 2" {
		t.Errorf("入っていれば尋ねない: asked=%d", h.asked)
	}
	// 字幕タブにメニューが出る（選んだ字幕のテンプレートの「字幕」と紛れるので、タブは直に切り替える）
	S.ClearSelection()
	st.bottomTab.Set(1)
	pump(tt, 2)
	if !tt.HasText("音声から字幕を作る") {
		t.Error("字幕タブに自動生成のメニュー")
	}
}
