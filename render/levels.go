package render

import (
	"context"
	"math"
)

// Levels はタイムラインの音（書き出す範囲）を window 秒ごとの RMS にする。無音カットに使う。
// Mixer で混ぜながら流すだけで、音を丸ごと展開しない。origin は最初の窓の時刻（タイムライン上）。
func (r *Renderer) Levels(ctx context.Context, window float64) (origin float64, rms []float32, err error) {
	m := r.NewMixer()
	defer m.Close()
	per := max(1, int(math.Round(window*MixRate)))
	buf := make([]float32, 2*per)
	rms = make([]float32, 0, int(m.Len())/per+1)
	for {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		n, _ := m.Read(buf) // Mixer は窓をまたがず要るぶんを埋めて返す。尽きたら 0
		if n == 0 {
			break
		}
		var sum float64
		for _, v := range buf[:n] {
			sum += float64(v) * float64(v)
		}
		rms = append(rms, float32(math.Sqrt(sum/float64(n))))
	}
	return r.Plan.Canvas.FrameTime(r.Plan.First), rms, nil
}
