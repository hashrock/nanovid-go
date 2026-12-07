# nanovid-go

[nanovid](../nanovid)（Swift / AVFoundation）を [MyGo](https://mygo.run/) で作り直す。
いまはレンダラと、それを確かめる CLI まで。

- Go 1.27 以上、MyGo v1.0.0-beta.2
- 既存の `.nanovid`（Swift 版の `project.json`）をそのまま読み書きできる

## 構成

```
model/      編集内容（Project・Clip・Track・テンプレート）。Swift 版と同じ JSON。描画にも OS にも触らない
timeline/   プロジェクト → 「どのコマに何が見え、何が鳴るか」（Plan）。純粋な計算
render/     Plan → MyGo の render.Composition（絵と音）。書き出し・1 コマ描画・プレビューが同じ経路を通る
internal/check   描いた絵の比較と、書き出しの往復検査（CLI と go test の両方から使う）
internal/sample  検査用のプロジェクトと素材を作る（素材は ffmpeg で作る）
cmd/nanovid      検査用 CLI
```

### レンダラの考え方

Swift 版は `AVMutableComposition` とカスタムコンポジタ（Core Image）で、プレビューと書き出しを
同じコンポジタに通していた。こちらは MyGo の `plugins/render` を土台にする。

- 1 コマは MyGo の ui のビューで、クリップ 1 本が 1 レイヤー（`render.Layer()`）。
  `Frame.Sequence` でクリップの区間だけ載せる。重なり順はトラックの順、同じトラックでは始まりの順
- 映像は `ui/video.Reader` で素材のコマを読み、`Bitmap.UpdateYUV` で貼る。
  読むのは描くとき（`Draw`）。ワーカーのゴルーチンで走るのでメインスレッドを塞がず、
  音を混ぜるためにコマを進めるだけのときは読まずに済む
- テキストはテンプレートを `ShapeRichTextWith` で組み、`Painter` で板と文字（縁取り・影）を描く。
  組み版はクリップごとに一度だけ。背景板が文字の実測範囲に追従する（`fitToNodeID`）のも Swift 版と同じ
- 配置（`MediaRect` / `OverlayRect`）は model に置き、描画と検査の説明（`Describe`）が同じ式を使う
- 音は素材の音を `Frame.Audio` で、クリップの区間・素材の開始位置・フェード込みの音量で鳴らす。
  映像トラックに置いたクリップの音も鳴らす（Swift 版と同じ）
- 描いた絵は GPU（Metal / Direct3D / Vulkan）で、符号化は OS のエンコーダ。CPU でも描ける

時刻はモデルでは秒（Swift 版と同じ）、計画からはコマ番号で扱う。編集でコマ境界に寄せてあるので丸めるだけでよい。

## 確かめる

```sh
go build -o bin/nanovid ./cmd/nanovid

bin/nanovid sample /tmp/s/sample.nanovid          # 検査用プロジェクト（映像・画像・4 種のテンプレート・音・読めない素材）
bin/nanovid info   /tmp/s/sample.nanovid          # 計画を JSON で（レイヤー・音・区間・描かないクリップ）
bin/nanovid frames /tmp/s/sample.nanovid --out /tmp/s/frames                 # 区間ごとに 1 枚 PNG ＋ report.json
bin/nanovid frames /tmp/s/sample.nanovid --at 1.5,3 --renderer both          # GPU と CPU で描いて比べる
bin/nanovid export /tmp/s/sample.nanovid -o /tmp/s/out.mp4
bin/nanovid verify /tmp/s/sample.nanovid --out /tmp/s/verify                 # 書き出した動画を読み戻して 1 コマ描画と比べる

go test ./...
```

`frames` の report.json には、各コマに描いたレイヤー（不透明度・置き場所・映像なら素材の時刻）が入る。
`verify` は最初・区間ごとの真ん中・最後のコマを、書き出した動画から読み戻して比べる。
隣のコマとも比べるので、1 コマずれていれば落ちる。

終了コード: 0 = 問題なし、1 = 失敗、2 = 描けないクリップがある・比べて差が許容を超えた
（`sample` は読めない素材をわざと 1 本含むので、`frames` と `export` は 2 で終わる）。

## Swift 版との違い・まだのこと

- 行送りは近似（CoreText の「書体の高さ＋lineSpacing」を、MyGo の「文字の大きさの倍数」1.2＋lineSpacing で置き換え）
- フォントの太さは NSFont.Weight（-1…1）を CSS の 100…900 に丸めている
- 素材の音は書き出しのときメモリに全部展開する（`render.OpenSound`）。長い素材では重い
- 編集 UI（プレビュー・タイムライン・インスペクタ）、無音カット、字幕の自動生成、録音、MCP はまだ
  - プレビューは同じ Composition を `render.NewPlayer` で流せるはず
