// Package exportjob は書き出しを別のプロセスで走らせる。
//
// MyGo の ui はシグナルの仕組みをウィンドウと共有しているので、ウィンドウを開いたまま
// 同じプロセスで書き出す（コマを組み立てるワーカーを走らせる）と食い合う。
// そこでアプリは自分自身（または CLI）をもう 1 つ起こし、プロジェクトを標準入力で渡し、
// 進み具合を標準出力で受け取る。中間ファイルは作らず、書き出しのメモリもアプリと分かれる。
package exportjob

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	mrender "github.com/egoist/mygo/plugins/render"

	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

// Arg は書き出し役として起こされたことを示す最初の引数。
const Arg = "__export-worker"

// Request は書き出し役に渡すもの（標準入力の JSON）。
type Request struct {
	Project model.Project `json:"project"`
	Base    string        `json:"base"`
	// Out は動画の書き出し先。空なら動画は書かず、Frame の 1 コマを JPEG で返す。
	Out string `json:"out"`
	// Frame は 1 コマを描くときの出力のコマ番号、MaxWidth はその幅（0 なら 960）。
	Frame    int `json:"frame"`
	MaxWidth int `json:"maxWidth"`
}

// Serve は書き出し役の本体。標準入力から Request を読み、書き出す。
// 標準出力に、進み具合を「P 済み 全部」、描かなかったクリップを「W 名前（理由）」で 1 行ずつ書く。
func Serve(in io.Reader, out io.Writer) error {
	var req Request
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		return fmt.Errorf("頼まれた内容が読めない: %w", err)
	}
	r, err := render.New(req.Project, req.Base)
	if err != nil {
		return err
	}
	for _, s := range append(r.Plan.Skipped, r.Problems...) {
		fmt.Fprintf(out, "W %s（%s）\n", s.Name, oneLine(s.Reason))
	}
	if req.Out == "" {
		w := req.MaxWidth
		if w <= 0 {
			w = 960
		}
		i := max(0, min(r.Plan.Frames-1, req.Frame))
		img, err := mrender.Still(r.PreviewComposition(min(w, r.Plan.Canvas.Width)), i, mrender.Options{})
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
			return err
		}
		fmt.Fprintf(out, "I %s\n", base64.StdEncoding.EncodeToString(b.Bytes()))
		return nil
	}
	o := mrender.Options{Progress: func(p mrender.Progress) {
		if p.Done%10 == 0 || p.Done == p.Frames {
			fmt.Fprintf(out, "P %d %d\n", p.Done, p.Frames)
		}
	}}
	if strings.EqualFold(filepath.Ext(req.Out), ".mov") {
		o.Codec = mrender.ProRes
	}
	if err := r.Video(context.Background(), req.Out, o); err != nil {
		os.Remove(req.Out)
		return err
	}
	return nil
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }

// Run は command（書き出し役を起こすコマンド。最後に Arg を付けて起こす）で書き出す。
// ctx を止めると書き出し役を止め、書きかけのファイルを消す。warnings は描かなかったクリップ。
func Run(ctx context.Context, command []string, req Request, report func(done, frames int)) (warnings []string, err error) {
	warnings, _, err = run(ctx, command, req, report)
	return warnings, err
}

// Still は 1 コマを JPEG で描く（Request.Frame・MaxWidth）。
func Still(ctx context.Context, command []string, req Request) (jpegData []byte, warnings []string, err error) {
	req.Out = ""
	warnings, jpegData, err = run(ctx, command, req, nil)
	if err == nil && jpegData == nil {
		err = errors.New("絵が返ってこない")
	}
	return jpegData, warnings, err
}

func run(ctx context.Context, command []string, req Request, report func(done, frames int)) (warnings []string, image []byte, err error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, nil, err
	}
	args := append(append([]string{}, command[1:]...), Arg)
	cmd := exec.CommandContext(ctx, command[0], args...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "P "):
			f := strings.Fields(line)
			if len(f) == 3 && report != nil {
				d, _ := strconv.Atoi(f[1])
				n, _ := strconv.Atoi(f[2])
				report(d, n)
			}
		case strings.HasPrefix(line, "W "):
			warnings = append(warnings, line[2:])
		case strings.HasPrefix(line, "I "):
			image, _ = base64.StdEncoding.DecodeString(line[2:])
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		if req.Out != "" {
			os.Remove(req.Out)
		}
		return warnings, nil, ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return warnings, nil, errors.New(msg)
	}
	return warnings, image, nil
}

// Main は書き出し役として起こされたなら書き出して終わる（main の頭で呼ぶ）。
func Main() {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != Arg {
		return
	}
	if err := Serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
