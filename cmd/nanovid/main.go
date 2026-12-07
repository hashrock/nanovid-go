// nanovid はプロジェクトを描いて確かめるためのコマンド。
//
//	nanovid sample  <出力.nanovid>                 検査用のプロジェクトと素材を作る（素材は ffmpeg で作る）
//	nanovid info    <プロジェクト>                 計画（レイヤー・音・区間・描かないクリップ）を JSON で出す
//	nanovid frames  <プロジェクト> [オプション]    コマを PNG に描き、report.json を書く
//	nanovid export  <プロジェクト> -o 出力.mp4     動画に書き出す
//	nanovid verify  <プロジェクト> [--out ディレクトリ]
//	                書き出した動画のコマを読み戻し、1 コマずつ描いた絵と比べる
//
// 終了コード: 0 = 問題なし、1 = 失敗、2 = 描けないクリップがある・比べて差が許容を超えた。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	mrender "github.com/egoist/mygo/plugins/render"

	"github.com/hashrock/nanovid-go/internal/check"
	"github.com/hashrock/nanovid-go/internal/exportjob"
	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

func main() {
	exportjob.Main() // アプリから書き出し役として起こされたとき
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	code := 0
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "sample":
		if len(args) != 1 {
			usage()
		}
		if err = sample.Make(args[0]); err == nil {
			fmt.Println(args[0])
		}
	case "info":
		err = runInfo(args)
	case "frames":
		code, err = runFrames(args)
	case "export":
		code, err = runExport(args)
	case "verify":
		code, err = runVerify(args)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func usage() {
	fmt.Fprintln(os.Stderr, `使い方:
  nanovid sample  <出力.nanovid>
  nanovid info    <プロジェクト>
  nanovid frames  <プロジェクト> [--at 秒,秒 | --frame 番号,番号] [--out ディレクトリ] [--renderer auto|gpu|cpu|both] [--tolerance 割合]
  nanovid export  <プロジェクト> -o 出力.mp4 [--codec h264|hevc|prores] [--renderer auto|gpu|cpu] [--ffmpeg]
  nanovid verify  <プロジェクト> [--out ディレクトリ] [--max-mean 平均差]`)
	os.Exit(1)
}

// parse はフラグと、位置引数（プロジェクトのパス）を順不同で読む。
func parse(fs *flag.FlagSet, args []string) (string, error) {
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return "", err
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	if len(pos) != 1 {
		return "", errors.New("プロジェクトのパスをひとつ渡す")
	}
	return pos[0], nil
}

func load(path string) (*render.Renderer, error) {
	p, base, err := model.Load(path)
	if err != nil {
		return nil, err
	}
	return render.New(p, base)
}

func parseRenderer(s string) (mrender.Renderer, error) {
	switch s {
	case "auto", "":
		return mrender.Auto, nil
	case "gpu":
		return mrender.GPU, nil
	case "cpu":
		return mrender.CPU, nil
	}
	return 0, fmt.Errorf("--renderer は auto / gpu / cpu: %s", s)
}

// MARK: - info

func runInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	path, err := parse(fs, args)
	if err != nil {
		return err
	}
	r, err := load(path)
	if err != nil {
		return err
	}
	pl := r.Plan
	type layer struct {
		ClipID string  `json:"clipID"`
		Name   string  `json:"name"`
		Kind   string  `json:"kind"`
		Z      int     `json:"z"`
		Start  int     `json:"startFrame"`
		End    int     `json:"endFrame"`
		Asset  string  `json:"asset,omitempty"`
		Opac   float64 `json:"opacity"`
	}
	type sound struct {
		ClipID string  `json:"clipID"`
		Asset  string  `json:"asset"`
		Start  int     `json:"startFrame"`
		End    int     `json:"endFrame"`
		Volume float64 `json:"volume"`
	}
	out := struct {
		Name     string       `json:"name"`
		Canvas   model.Canvas `json:"canvas"`
		First    int          `json:"firstFrame"`
		Frames   int          `json:"frames"`
		Duration float64      `json:"duration"`
		Segments []int        `json:"segments"`
		Layers   []layer      `json:"layers"`
		Sounds   []sound      `json:"sounds"`
		Skipped  any          `json:"skipped"`
		Problems any          `json:"problems"`
	}{Name: pl.Project.Name, Canvas: pl.Canvas, First: pl.First, Frames: pl.Frames,
		Duration: float64(pl.Frames) / float64(pl.Canvas.FPS), Segments: pl.Segments(),
		Skipped: pl.Skipped, Problems: r.Problems}
	for _, l := range pl.Layers {
		e := layer{ClipID: l.Clip.ID, Name: l.Clip.Name, Kind: string(l.Kind), Z: l.Z, Start: l.Start, End: l.End, Opac: l.Clip.Opacity}
		if l.Asset != nil {
			e.Asset = l.Asset.DisplayName
		}
		out.Layers = append(out.Layers, e)
	}
	for _, s := range pl.Sounds {
		out.Sounds = append(out.Sounds, sound{ClipID: s.Clip.ID, Asset: s.Asset.DisplayName, Start: s.Start, End: s.End, Volume: s.Clip.Volume})
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// MARK: - frames

type frameEntry struct {
	Frame      int                `json:"frame"`
	Time       float64            `json:"time"`
	Files      map[string]string  `json:"files"`
	Layers     []render.LayerInfo `json:"layers"`
	Comparison *comparison        `json:"comparison,omitempty"`
	Errors     map[string]string  `json:"errors,omitempty"`
	Elapsed    map[string]float64 `json:"elapsedMs"`
}

type comparison struct {
	MeanDifference  float64 `json:"meanDifference"`
	ChangedFraction float64 `json:"changedFraction"`
	WithinTolerance bool    `json:"withinTolerance"`
}

func runFrames(args []string) (int, error) {
	fs := flag.NewFlagSet("frames", flag.ExitOnError)
	at := fs.String("at", "", "描く時刻（タイムラインの秒）をカンマで。省くと区間ごとに 1 枚")
	frames := fs.String("frame", "", "描くコマ（出力のコマ番号）をカンマで")
	out := fs.String("out", filepath.Join(os.TempDir(), "nanovid-frames"), "書き出し先")
	which := fs.String("renderer", "auto", "auto / gpu / cpu / both（GPU と CPU を比べる）")
	tolerance := fs.Float64("tolerance", 0.002, "both で「違う」とみなす、差のある画素の割合")
	path, err := parse(fs, args)
	if err != nil {
		return 1, err
	}
	r, err := load(path)
	if err != nil {
		return 1, err
	}
	pl := r.Plan

	var idx []int
	switch {
	case *frames != "":
		for _, f := range strings.Split(*frames, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(f))
			if err != nil || n < 0 || n >= pl.Frames {
				return 1, fmt.Errorf("--frame は 0…%d のコマ番号: %q", pl.Frames-1, f)
			}
			idx = append(idx, n)
		}
	case *at != "":
		for _, f := range strings.Split(*at, ",") {
			t, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
			if err != nil {
				return 1, fmt.Errorf("--at は秒をカンマで並べる: %q", f)
			}
			idx = append(idx, pl.OutputFrame(t))
		}
	default:
		idx = pl.SegmentMidpoints()
	}

	renderers := map[string]mrender.Renderer{}
	if *which == "both" {
		renderers["gpu"], renderers["cpu"] = mrender.GPU, mrender.CPU
	} else {
		rr, err := parseRenderer(*which)
		if err != nil {
			return 1, err
		}
		renderers[*which] = rr
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return 1, err
	}

	fmt.Printf("プロジェクト: %s  %dx%d %dfps / %d コマ（%.2f 秒）/ 描く %d 枚\n",
		pl.Project.Name, pl.Canvas.Width, pl.Canvas.Height, pl.Canvas.FPS, pl.Frames,
		float64(pl.Frames)/float64(pl.Canvas.FPS), len(idx))
	ok := true
	for _, s := range append(pl.Skipped, r.Problems...) {
		fmt.Printf("  描かないクリップ: %s（%s）\n", s.Name, s.Reason)
		ok = false
	}

	comp := r.Composition()
	var entries []frameEntry
	for _, i := range idx {
		e := frameEntry{Frame: i, Time: pl.Time(i), Files: map[string]string{}, Layers: r.Describe(i), Elapsed: map[string]float64{}}
		imgs := map[string]*imageRGBA{}
		for name, rr := range renderers {
			start := time.Now()
			img, err := mrender.Still(comp, i, mrender.Options{Renderer: rr})
			e.Elapsed[name] = float64(time.Since(start).Microseconds()) / 1000
			if err != nil {
				if e.Errors == nil {
					e.Errors = map[string]string{}
				}
				e.Errors[name] = err.Error()
				ok = false
				continue
			}
			file := fmt.Sprintf("f%05d-%s.png", i, name)
			if err := writePNG(filepath.Join(*out, file), img); err != nil {
				return 1, err
			}
			e.Files[name] = file
			imgs[name] = img
		}
		line := fmt.Sprintf("  コマ %5d（%7.3f 秒）レイヤー %d", i, e.Time, len(e.Layers))
		if a, b := imgs["gpu"], imgs["cpu"]; a != nil && b != nil {
			mean, changed, diff := check.Compare(a, b)
			e.Comparison = &comparison{MeanDifference: mean, ChangedFraction: changed, WithinTolerance: changed <= *tolerance}
			line += fmt.Sprintf("  差 %.2f%%（平均 %.2f）", changed*100, mean)
			if !e.Comparison.WithinTolerance {
				ok = false
				line += "  ← 違う"
				file := fmt.Sprintf("f%05d-diff.png", i)
				if err := writePNG(filepath.Join(*out, file), diff); err != nil {
					return 1, err
				}
				e.Files["diff"] = file
			}
		}
		for k, v := range e.Errors {
			line += fmt.Sprintf("  失敗 %s: %s", k, v)
		}
		fmt.Println(line)
		entries = append(entries, e)
	}

	report := struct {
		Project  string       `json:"project"`
		Canvas   model.Canvas `json:"canvas"`
		Frames   int          `json:"frames"`
		Entries  []frameEntry `json:"entries"`
		Skipped  any          `json:"skipped"`
		Problems any          `json:"problems"`
		OK       bool         `json:"ok"`
	}{path, pl.Canvas, pl.Frames, entries, pl.Skipped, r.Problems, ok}
	data, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(filepath.Join(*out, "report.json"), data, 0o644); err != nil {
		return 1, err
	}
	abs, _ := filepath.Abs(*out)
	if ok {
		fmt.Println("OK", abs)
		return 0, nil
	}
	fmt.Println("描けないクリップか差あり", abs)
	return 2, nil
}

// MARK: - export

func runExport(args []string) (int, error) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	out := fs.String("o", "", "出力（.mp4 / .mov）")
	codec := fs.String("codec", "h264", "h264 / hevc / prores")
	which := fs.String("renderer", "auto", "auto / gpu / cpu")
	ffmpeg := fs.Bool("ffmpeg", false, "OS のエンコーダでなく ffmpeg で符号化する")
	cfr := fs.Bool("cfr", true, "止まった区間もコマを詰める（一定のコマ速度）")
	path, err := parse(fs, args)
	if err != nil {
		return 1, err
	}
	if *out == "" {
		return 1, errors.New("-o で出力先を渡す")
	}
	rr, err := parseRenderer(*which)
	if err != nil {
		return 1, err
	}
	codecs := map[string]mrender.Codec{"h264": mrender.H264, "hevc": mrender.HEVC, "prores": mrender.ProRes}
	c, okc := codecs[*codec]
	if !okc {
		return 1, fmt.Errorf("--codec は h264 / hevc / prores: %s", *codec)
	}
	r, err := load(path)
	if err != nil {
		return 1, err
	}
	for _, s := range append(r.Plan.Skipped, r.Problems...) {
		fmt.Printf("  描かないクリップ: %s（%s）\n", s.Name, s.Reason)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	o := mrender.Options{Renderer: rr, Codec: c, ConstantFrameRate: *cfr,
		Progress: progress(r.Plan.Canvas.FPS)}
	if *ffmpeg {
		o.Encoder = mrender.FFmpeg
	}
	start := time.Now()
	err = r.Video(ctx, *out, o)
	fmt.Println()
	if err != nil {
		return 1, err
	}
	abs, _ := filepath.Abs(*out)
	fmt.Printf("%s（%v）\n", abs, time.Since(start).Round(time.Millisecond))
	if len(r.Plan.Skipped)+len(r.Problems) > 0 {
		return 2, nil
	}
	return 0, nil
}

// progress は 1 秒ぶん進むごとと最後に、進み具合を 1 行で書き直す。
func progress(fps int) func(mrender.Progress) {
	return func(p mrender.Progress) {
		if p.Done%fps == 0 || p.Done == p.Frames {
			fmt.Printf("\r%s: %d/%d コマ, %.0f fps ", p.Renderer, p.Done, p.Frames, float64(p.Done)/p.Elapsed.Seconds())
		}
	}
}
