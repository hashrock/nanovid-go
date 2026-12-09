package preview

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/check"
	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

func samplePreview(t testing.TB) *Preview {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無いので素材を作れない")
	}
	path := filepath.Join(t.TempDir(), "sample.nanovid")
	if err := sample.Make(path); err != nil {
		t.Fatal(err)
	}
	proj, base, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := render.New(proj, base)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(r, Options{Width: 480, Mute: true, NoStill: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestPreviewControls(t *testing.T) {
	p := samplePreview(t)
	tt := ui.NewTester(p.View, 1280, 800)

	if !tt.HasText("コマ 0") || !tt.HasExactText("横長") {
		t.Fatalf("最初のコマ: %q", tt.Texts())
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tt.Click("次のコマ"))
	if !tt.HasText("コマ 1") {
		t.Errorf("コマ送り: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnd)
	if !tt.HasText("コマ 179") || !tt.HasExactText("タイトル") || !tt.HasText("描けない") {
		t.Errorf("末尾: %q", tt.Texts())
	}
	tt.Key(ui.Shift, ui.KeyLeft)
	if !tt.HasText("コマ 149") {
		t.Errorf("1 秒戻す: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyHome)
	if !tt.HasText("コマ 0") {
		t.Errorf("先頭: %q", tt.Texts())
	}

	must(tt.Click("再生"))
	if !tt.HasText("一時停止") {
		t.Fatalf("再生にならない: %q", tt.Texts())
	}
	tt.Advance(time.Second)
	must(tt.Click("一時停止"))
	if f := p.shown.Peek(); f < 15 || f > 45 {
		t.Errorf("1 秒再生して止めたら %d コマ目", f)
	}
	// バインディングの外でシグナルを読んで、変化に付いていけない所が無いこと。
	if u := check.AppReads(tt.Untracked()); len(u) > 0 {
		t.Errorf("追跡されていない読み取り: %v", u)
	}
}
