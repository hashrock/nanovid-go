package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
)

// memoryBudget は検査用プロジェクトを書き出すときに許す、プロセスの最大メモリ。
//
// いま（Apple M2 Pro）で約 140MB。素材の音を丸ごと展開すると、この試験の
// 30 分の音だけで 700MB 近く増えるので、それを確実に捕まえられる上限にしてある。
const memoryBudget = 320 << 20

// 長い素材の一部だけを使っても、メモリは使う長さのぶんしか増えないこと。
// 省メモリの方針を守れているかを、本物の書き出し（別プロセス）の最大メモリで確かめる。
func TestExportMemoryBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("書き出しを走らせるので -short では飛ばす")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無いので素材を作れない")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "nanovid")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	// 検査用プロジェクトの BGM を 30 分の音に差し替え、その 600 秒目から 6 秒だけ使う。
	pkg := filepath.Join(dir, "sample.nanovid")
	if err := sample.Make(pkg); err != nil {
		t.Fatal(err)
	}
	if err := sample.WriteToneWAV(filepath.Join(dir, "media", "tone.wav"), 48000, 30*60, 0, 30*60, 523); err != nil {
		t.Fatal(err)
	}
	p, _, err := model.Load(pkg)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for ti := range p.Tracks {
		for ci := range p.Tracks[ti].Clips {
			if c := &p.Tracks[ti].Clips[ci]; c.Name == "BGM" {
				c.Content.Media.SourceStart = 600
				found = true
			}
		}
	}
	if !found {
		t.Fatal("BGM のクリップが無い")
	}
	if err := model.Save(p, pkg); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "export", pkg, "-o", filepath.Join(dir, "out.mp4"))
	out, err := cmd.CombinedOutput()
	// 検査用プロジェクトは読めない素材を 1 本含むので、終了コードは 2。
	if ee, ok := err.(*exec.ExitError); err != nil && !(ok && ee.ExitCode() == 2) {
		t.Fatalf("export: %v\n%s", err, out)
	}
	peak := maxRSS(cmd)
	t.Logf("最大メモリ %.0f MB（上限 %d MB）", float64(peak)/(1<<20), memoryBudget>>20)
	if peak > memoryBudget {
		t.Errorf("最大メモリ %.0f MB が上限 %d MB を超えた", float64(peak)/(1<<20), memoryBudget>>20)
	}
}

// maxRSS は終わったプロセスの最大常駐メモリ（バイト）。macOS はバイト、Linux は KB で返す。
func maxRSS(cmd *exec.Cmd) int64 {
	ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return ru.Maxrss
	}
	return ru.Maxrss << 10
}
