# 国旗图片

这里的 PNG 是 Twemoji 的国旗图形，来自 [jdecked/twemoji](https://github.com/jdecked/twemoji) 的 release
tag **v17.0.3**（仓库的 `assets/72x72` 目录）。

- 只取出 regional indicator 序列的国旗（两个字母的国家代码，文件名形如 `1f1ed-1f1f0.png` 即 HK），
  subdivision tag flag（如 `1f3f4-e0067-e0062-e0065-e006e-e0067-e007f.png`，英格兰等）不在这里。
- 文件名是两个 regional indicator 的小写十六进制码点，顺序与 emoji 一致；`internal/handler/flags_windows.go`
  的 `flagPath` 按同样的规则由 ISO 3166 alpha-2 代码拼出路径。
- 图形以 CC BY 4.0 授权，版权归 Copyright 2020 Twitter, Inc and other contributors，协议原文见
  [LICENSE-GRAPHICS](LICENSE-GRAPHICS)。改动仅限挑选所需文件。

Windows 的 Segoe UI Emoji 没有国旗字形，界面用这里的图片画国旗；缺图或代码无效时显示国家代码文本。
