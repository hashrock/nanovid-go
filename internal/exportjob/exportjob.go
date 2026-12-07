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
	"encoding/json"
	"errors"
	"fmt"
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
	Out     string        `json:"out"`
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
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	args := append(append([]string{}, command[1:]...), Arg)
	cmd := exec.CommandContext(ctx, command[0], args...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(stdout)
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
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		os.Remove(req.Out)
		return warnings, ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return warnings, errors.New(msg)
	}
	return warnings, nil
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
