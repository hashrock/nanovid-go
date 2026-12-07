package render_test

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/audio"
	mrender "github.com/egoist/mygo/plugins/render"

	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

// 音のクリップは、鳴らす範囲だけを素材から切り出して展開する。そのとき
// 鳴り始めの位置がずれないことを確かめる。
//
// 素材は 30 秒で、10〜11 秒にだけ音がある。クリップはタイムラインの 0 秒から 3 秒、
// 素材の 9 秒目からで、書き出す範囲は 0.5〜3 秒。音は出力の 0.5〜1.5 秒に来るはず。
//
// フェードが無ければ、範囲の外の頭は計画の時点で切られる。フェードイン（1 秒）が
// あると頭は切れない（フェードの途中で切ると見え方が変わる）ので、範囲の前へ
// はみ出したまま残り、鳴らすときにそのぶん素材の先から鳴らす。両方を見る。
func TestSoundRange(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "tone.wav")
	if err := sample.WriteToneWAV(wav, 44100, 30, 10, 11, 440); err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{"WAV": wav}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		m4a := filepath.Join(dir, "tone.m4a")
		if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-i", wav, "-c:a", "aac", m4a).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v %s", err, out)
		}
		sources["AAC (m4a)"] = m4a
	}
	for name, src := range sources {
		for _, fade := range []model.Fade{{}, {In: 1}} {
			t.Run(fmt.Sprintf("%s/フェードイン%g秒", name, fade.In), func(t *testing.T) {
				p := model.Starter()
				p.Canvas = model.Canvas{Width: 320, Height: 180, FPS: 30, BackgroundColor: model.Black}
				p.OutputRange = &model.OutputRange{Start: 0.5, End: 3}
				a := model.Asset{ID: model.NewID(), Path: src, DisplayName: name, Kind: model.AssetAudio, Duration: 30, HasAudio: true}
				p.Assets = []model.Asset{a}
				p.Tracks[2].Clips = []model.Clip{{ID: model.NewID(), Name: "tone", Start: 0, Duration: 3, Opacity: 1, Volume: 1,
					Transform: model.Identity, Fade: fade, Content: model.ClipContent{Media: &model.MediaRef{AssetID: a.ID, SourceStart: 9}}}}
				r, err := render.New(p, dir)
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Problems) > 0 {
					t.Fatalf("problems: %+v", r.Problems)
				}
				out := filepath.Join(t.TempDir(), "out.mp4")
				if err := r.Video(t.Context(), out, mrender.Options{}); err != nil {
					t.Fatal(err)
				}
				level := rmsOf(t, out)
				for _, w := range []struct {
					from, to float64
					loud     bool
				}{{0.05, 0.42, false}, {0.6, 1.4, true}, {1.58, 2.4, false}} {
					v := level(w.from, w.to)
					if w.loud && v < 0.2 || !w.loud && v > 0.02 {
						t.Errorf("%.2f〜%.2f 秒の RMS %.4f（音があるはず: %v）", w.from, w.to, v, w.loud)
					}
				}
			})
		}
	}
}

// rmsOf は書き出した動画の音を読み、区間の RMS を返す関数を作る。
func rmsOf(t *testing.T, path string) func(from, to float64) float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		t.Fatal(err)
	}
	ch, rate := d.Channels(), float64(d.SampleRate())
	var pcm []float32
	buf := make([]float32, 4096*ch)
	for {
		n, err := d.Read(buf)
		pcm = append(pcm, buf[:n]...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return func(from, to float64) float64 {
		lo, hi := int(from*rate)*ch, min(len(pcm), int(to*rate)*ch)
		if hi <= lo {
			return 0
		}
		var sum float64
		for _, v := range pcm[lo:hi] {
			sum += float64(v) * float64(v)
		}
		return math.Sqrt(sum / float64(hi-lo))
	}
}
