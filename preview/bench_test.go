package preview

import (
	"context"
	"fmt"
	"image"
	"testing"

	mrender "github.com/egoist/mygo/plugins/render"
)

// プレビューのコマを CPU で描く速さ（素材の読み込み込み）。
// 実時間で流すには 1 コマ 33ms（30fps）に収まってほしい。
//
//	go test ./preview -run x -bench PreviewFrame -benchtime 1x
func BenchmarkPreviewFrame(b *testing.B) {
	p := samplePreview(b)
	for _, width := range []int{640, 960, 1280, 1920} {
		b.Run(fmt.Sprintf("幅%d", width), func(b *testing.B) {
			comp := p.R.PreviewComposition(width)
			for b.Loop() {
				n := 0
				err := mrender.Frames(context.Background(), comp, mrender.Options{Renderer: mrender.CPU, Workers: 1},
					func(int, *image.RGBA) error { n++; return nil })
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(n), "ms/コマ")
			}
		})
	}
}
