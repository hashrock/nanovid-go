package render

import (
	"io"
	"math"
	"os"

	"github.com/egoist/mygo/audio"

	"github.com/hashrock/nanovid-go/timeline"
)

// MixRate はタイムラインの音を混ぜる速さ（フレーム/秒）。出力はステレオ。
const MixRate = 48000

// Mixer はタイムラインの音を、鳴らす端から混ぜて渡す audio.Decoder。
// プレビューで audio.Player に渡して鳴らす。
//
// 書き出し（render.Video）は音を前もって展開して渡すが、プレビューは
// 何度も行き来するので、素材は開いたまま少しずつ読み、メモリには
// 読みかけの数千フレームしか持たない。位置 0 は出力の最初のコマ。
//
// 素材の速さが MixRate と違えば、線形補間で合わせる（プレビューの音質としては十分）。
// audio.Player は 1 つのゴルーチンからしか呼ばないので、ロックは持たない。
type Mixer struct {
	plan    *timeline.Plan
	streams []*clipStream
	pos     int64 // 出力のフレーム位置
	total   int64
}

// clipStream は音のクリップ 1 本の読み手。最初に要るときに素材を開く。
type clipStream struct {
	snd  timeline.Sound
	path string
	// タイムライン上で鳴る [start, end) 秒と、その頭で鳴る素材の秒。
	start, end, source float64

	f    *os.File
	d    audio.Decoder
	rate float64
	ch   int
	err  error

	// buf は素材の bufAt フレーム目からの、読んだぶん（ステレオに直してある）。
	buf   [][2]float32
	bufAt int64
	eof   bool
	raw   []float32 // 読み込みの作業場所
}

// NewMixer はタイムラインの音を混ぜるデコーダを作る。読めない素材のクリップは鳴らさない。
func (r *Renderer) NewMixer() *Mixer {
	pl := r.Plan
	m := &Mixer{plan: pl, total: int64(math.Round(float64(pl.Frames) / float64(pl.Canvas.FPS) * MixRate))}
	broken := map[string]bool{}
	for _, p := range r.Problems {
		broken[p.ClipID] = true
	}
	for _, snd := range pl.Sounds {
		if broken[snd.Clip.ID] {
			continue
		}
		m.streams = append(m.streams, &clipStream{
			snd:    snd,
			path:   snd.Asset.Resolve(r.base),
			start:  pl.Canvas.FrameTime(snd.Start),
			end:    pl.Canvas.FrameTime(snd.End),
			source: snd.Clip.Content.Media.SourceStart,
		})
	}
	return m
}

func (m *Mixer) SampleRate() int { return MixRate }
func (m *Mixer) Channels() int   { return 2 }
func (m *Mixer) Len() int64      { return m.total }

func (m *Mixer) SetPosition(frame int64) error {
	m.pos = max(0, min(frame, m.total))
	return nil
}

func (m *Mixer) Read(buf []float32) (int, error) {
	if m.pos >= m.total {
		return 0, io.EOF
	}
	n := min(int64(len(buf)/2), m.total-m.pos)
	out := buf[:n*2]
	clear(out)

	t0 := m.plan.Canvas.FrameTime(m.plan.First) + float64(m.pos)/MixRate
	t1 := t0 + float64(n)/MixRate
	for _, s := range m.streams {
		if s.end <= t0 || s.start >= t1 || s.err != nil {
			continue
		}
		for k := range n {
			t := t0 + float64(k)/MixRate
			if t < s.start || t >= s.end {
				continue
			}
			l, r, ok := s.at(s.source + (t - s.start))
			if !ok {
				break
			}
			v := float32(s.snd.Clip.EffectiveVolume(t))
			out[2*k] += l * v
			out[2*k+1] += r * v
		}
	}
	for i, v := range out {
		out[i] = max(-1, min(1, v))
	}
	m.pos += n
	return int(n * 2), nil
}

// Close は開いている素材を閉じる。audio.Player は閉じるときにこれを呼ぶ。
func (m *Mixer) Close() error {
	for _, s := range m.streams {
		s.close()
	}
	return nil
}

// at は素材の sec 秒の音（左右）。素材が尽きたら ok が false。
func (s *clipStream) at(sec float64) (l, r float32, ok bool) {
	if s.d == nil && !s.open() {
		return 0, 0, false
	}
	x := sec * s.rate
	i := int64(math.Floor(x))
	a, okA := s.frame(i)
	if !okA {
		return 0, 0, false
	}
	b, okB := s.frame(i + 1)
	if !okB {
		b = a
	}
	f := float32(x - float64(i))
	return a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f, true
}

func (s *clipStream) open() bool {
	if s.err != nil {
		return false
	}
	s.f, s.err = os.Open(s.path)
	if s.err != nil {
		return false
	}
	s.d, _, s.err = audio.NewDecoder(s.f)
	if s.err != nil {
		s.f.Close()
		return false
	}
	s.rate, s.ch = float64(s.d.SampleRate()), s.d.Channels()
	return true
}

// frame は素材の i フレーム目。手元に無ければ読む。少し先なら読み進め、
// 前や遠い先（シーク）なら読み直す。手元には読みかけのぶんしか持たない。
func (s *clipStream) frame(i int64) ([2]float32, bool) {
	if i < 0 {
		return [2]float32{}, true
	}
	end := s.bufAt + int64(len(s.buf))
	if i < s.bufAt || i > end+int64(s.rate) {
		if err := s.d.SetPosition(i); err != nil {
			s.err = err
			return [2]float32{}, false
		}
		s.buf, s.bufAt, s.eof = s.buf[:0], i, false
	}
	for i >= s.bufAt+int64(len(s.buf)) {
		if s.eof {
			return [2]float32{}, false
		}
		// 使い終わった頭を捨ててから読む。補間に 1 つ前が要るので 1 フレーム残す。
		if drop := i - 1 - s.bufAt; drop > 0 && drop <= int64(len(s.buf)) {
			s.buf = s.buf[drop:]
			s.bufAt += drop
		}
		s.fill()
	}
	return s.buf[i-s.bufAt], true
}

func (s *clipStream) fill() {
	if s.raw == nil {
		s.raw = make([]float32, 2048*s.ch)
	}
	raw := s.raw
	n, err := s.d.Read(raw)
	for k := 0; k+s.ch <= n; k += s.ch {
		l := raw[k]
		r := l
		if s.ch > 1 {
			r = raw[k+1]
		}
		s.buf = append(s.buf, [2]float32{l, r})
	}
	if err != nil || n == 0 {
		s.eof = true
	}
}

func (s *clipStream) close() {
	if s.f != nil {
		s.f.Close()
		s.f, s.d = nil, nil
	}
}
