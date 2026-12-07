package render

import (
	"context"
	"fmt"
	"io"
)

// MonoPCM は書き出す範囲の音を、rate（MixRate を割り切る速さ）のモノラルに混ぜて、
// およそ chunk 秒ずつ fn に渡す。at はその頭のタイムラインの秒。
// 書き起こしに音を渡すためのもので、ファイルは書かない（Mixer で少しずつ読む）。
func (r *Renderer) MonoPCM(ctx context.Context, rate int, chunk float64, fn func(samples []float32, at float64) error) error {
	if rate <= 0 || MixRate%rate != 0 {
		return fmt.Errorf("音の速さ %d は %d を割り切らない", rate, MixRate)
	}
	step := MixRate / rate
	m := r.NewMixer()
	defer m.Close()
	start := r.Plan.Canvas.FrameTime(r.Plan.First)
	n := max(1, int(chunk*float64(rate)))
	buf := make([]float32, n*step*2)
	out := make([]float32, 0, n)
	var done int64 // 渡した出力のサンプル数
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		k, err := readFull(m, buf)
		frames := k / 2
		out = out[:0]
		for i := 0; i+step <= frames; i += step {
			var sum float32
			for j := range step {
				sum += buf[2*(i+j)] + buf[2*(i+j)+1]
			}
			out = append(out, sum/float32(2*step))
		}
		if len(out) > 0 {
			if ferr := fn(out, start+float64(done)/float64(rate)); ferr != nil {
				return ferr
			}
			done += int64(len(out))
		}
		if err != nil {
			return nil // 終わり（端数のサンプルは捨てる）
		}
	}
}

// readFull は buf が埋まるか、音が尽きるまで読む。尽きたら io.EOF。
func readFull(m *Mixer, buf []float32) (int, error) {
	k := 0
	for k < len(buf) {
		n, err := m.Read(buf[k:])
		k += n
		if err != nil {
			return k, err
		}
		if n == 0 {
			return k, io.EOF
		}
	}
	return k, nil
}
