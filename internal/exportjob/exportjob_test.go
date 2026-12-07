package exportjob_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashrock/nanovid-go/internal/exportjob"
	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
)

// 書き出し役を別のプロセスで起こし、動画と 1 コマを受け取る。
// NANOVID_WORKER にコマンドを渡すとそれを使う（.app の中の実行ファイルを確かめるとき）。
func TestRunAndStill(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無い")
	}
	dir := t.TempDir()
	worker := os.Getenv("NANOVID_WORKER")
	if worker == "" {
		worker = filepath.Join(dir, "nanovid")
		if out, err := exec.Command("go", "build", "-o", worker, "github.com/hashrock/nanovid-go/cmd/nanovid").CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	path := filepath.Join(dir, "s.nanovid")
	if err := sample.Make(path); err != nil {
		t.Fatal(err)
	}
	p, base, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := []string{worker}

	img, warnings, err := exportjob.Still(context.Background(), cmd, exportjob.Request{Project: p, Base: base, Frame: 45, MaxWidth: 320})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(img))
	if err != nil || cfg.Width != 320 || cfg.Height != 180 {
		t.Errorf("1 コマ: %+v %v", cfg, err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "読めない素材") {
		t.Errorf("描かないクリップ: %v", warnings)
	}

	out := filepath.Join(dir, "out.mp4")
	last := 0
	_, err = exportjob.Run(context.Background(), cmd, exportjob.Request{Project: p, Base: base, Out: out}, func(d, n int) { last = d })
	if err != nil || last != 180 {
		t.Fatalf("書き出し: %v（%d コマまで）", err, last)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() < 10000 {
		t.Errorf("動画: %v", err)
	}

	// 止めたら書きかけを消す
	ctx, cancel := context.WithCancel(context.Background())
	out2 := filepath.Join(dir, "cancel.mp4")
	_, err = exportjob.Run(ctx, cmd, exportjob.Request{Project: p, Base: base, Out: out2}, func(d, n int) {
		if d >= 20 {
			cancel()
		}
	})
	if err != context.Canceled {
		t.Errorf("止めたのに: %v", err)
	}
	if _, err := os.Stat(out2); !os.IsNotExist(err) {
		t.Errorf("書きかけが残っている: %v", err)
	}
}
