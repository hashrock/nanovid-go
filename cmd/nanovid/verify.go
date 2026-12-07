package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	mrender "github.com/egoist/mygo/plugins/render"

	"github.com/hashrock/nanovid-go/internal/check"
)

// runVerify は書き出しの経路（エンコーダを通した動画）と、1 コマずつ描く経路が
// 同じ絵を出すかを確かめる。Swift 版の --render --path both にあたる。
func runVerify(args []string) (int, error) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	out := fs.String("out", filepath.Join(os.TempDir(), "nanovid-verify"), "書き出し先")
	maxMean := fs.Float64("max-mean", 4, "許す差の平均（0…255）。H.264 の劣化を見込む")
	path, err := parse(fs, args)
	if err != nil {
		return 1, err
	}
	r, err := load(path)
	if err != nil {
		return 1, err
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return 1, err
	}
	start := time.Now()
	res, err := check.Verify(context.Background(), r, filepath.Join(*out, "verify.mp4"), *maxMean,
		mrender.Options{Progress: progress(r.Plan.Canvas.FPS)})
	fmt.Println()
	if err != nil {
		return 1, err
	}
	fmt.Printf("書き出しと比較 %v / %s\n", time.Since(start).Round(time.Millisecond), res.Size)
	for _, e := range res.Entries {
		line := fmt.Sprintf("  コマ %5d（%7.3f 秒）差の平均 %.2f、違う画素 %.3f%%", e.Frame, e.Time, e.Mean, e.Changed*100)
		if e.Neighbor != nil {
			line += fmt.Sprintf("（隣のコマとは %.3f%%）", *e.Neighbor*100)
		}
		if !e.OK {
			line += "  ← 違う"
			for name, img := range map[string]any{"still": e.Still, "back": e.Back, "diff": e.Diff} {
				_ = writePNG(filepath.Join(*out, fmt.Sprintf("f%05d-%s.png", e.Frame, name)), img.(imageRGBAer))
			}
		}
		fmt.Println(line)
	}
	data, _ := json.MarshalIndent(res, "", "  ")
	if err := os.WriteFile(filepath.Join(*out, "verify.json"), data, 0o644); err != nil {
		return 1, err
	}
	if res.OK {
		fmt.Println("OK", *out)
		return 0, nil
	}
	fmt.Println("違うコマあり", *out)
	return 2, nil
}
