<div align="center">

# 录音标注工坊

**把一段录音，整理成用得上的每一句话。**

<sub>Audio Annotation · Future Props Lab</sub>

<p>
  <a href="#quick-start">快速开始</a> ·
  <a href="#showcase">功能展示</a> ·
  <a href="#documentation">使用文档</a> ·
  <a href="#ecosystem">更多工坊</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/cover-dark.webp" />
  <img src="docs/images/readme/cover.webp" alt="录音标注工坊首页：标题、操作入口与演示项目（已脱敏）" width="100%" />
</picture>

</div>

从 WAV 或录音出发，在波形上切分片段，标注说话人、情绪与文本。校对完成后导出标注，或把对白片段继续交给 Galgame 工坊。

## 创作亮点

| 能力 | 你可以做什么 |
| --- | --- |
| **波形与切分** | 导入录音，缩放、试听和调整片段范围。 |
| **说话人与情绪** | 维护说话人、多说话人及情绪标注。 |
| **转录与校对** | 语音识别接入、文本校对和多语言版本。 |
| **导出与交接** | 导出标注，复用对白片段并交接 Galgame。 |

**使用流程**：导入录音 → 波形切分 → 标注说话人与情绪 → 转录或校对文本 → 导出与交接。

<a id="showcase"></a>

## 看看实际工作界面

### 沿着波形，找到每一句话的位置

查看整段录音与片段边界，缩放波形、试听片段，把文本和声音放在同一个时间范围里。

<a href="docs/images/readme/waveform.webp"><img src="docs/images/readme/waveform.webp" alt="录音标注工坊：沿着波形，找到每一句话的位置" width="100%" /></a>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>谁在说，怎么说，都标清楚</strong><br /><br />
      <a href="docs/images/readme/speakers.webp"><img src="docs/images/readme/speakers.webp" alt="谁在说，怎么说，都标清楚" width="100%" /></a>
      <p>为片段分配说话人、情绪与校对状态，让录音从一整条音轨变成可以检索和复用的片段。</p>
    </td>
    <td width="50%" valign="top">
      <strong>同一段声音，维护不同语言的文本</strong><br /><br />
      <a href="docs/images/readme/transcript.webp"><img src="docs/images/readme/transcript.webp" alt="同一段声音，维护不同语言的文本" width="100%" /></a>
      <p>在片段内编辑、校对和切换语言版本；配置语音识别模型后，也可转写当前片段。</p>
    </td>
  </tr>
</table>

### 整理好的对白，接着进入创作

导出标注与片段信息，或通过已有交接流程把对白带入 Galgame 剧情。

<a href="docs/images/readme/export.webp"><img src="docs/images/readme/export.webp" alt="录音标注工坊：整理好的对白，接着进入创作" width="100%" /></a>

配图来自公开演示项目「海风书屋」。封面为已脱敏的实际首页，功能图为实际界面；模型能力需配置对应服务。

<a id="quick-start"></a>

## 开始你的第一次创作

准备 Git、Python 3.11+、Node.js 22.12+、pnpm、uv 和 FFmpeg/ffprobe，然后执行：

```sh
git clone https://github.com/future-props-lab/audio-annotation.git
cd audio-annotation
pnpm run setup --desktop
pnpm --dir desktop start
```

安装脚本会按 `fpl-core.lock.json` 获取固定版本的公共 Core，并准备依赖和界面，无需手动克隆 Core。桌面入口将公共能力内嵌运行。当前桌面支持范围、构建说明与验收状态见[桌面文档](docs/desktop.md)。

<a id="documentation"></a>

## 使用与开发文档

| 入口 | 内容 |
| --- | --- |
| [使用、运行与维护](docs/usage-and-maintenance.md) | 源码安装、兼容服务、账号、存储、迁移与恢复 |
| [桌面开发与构建](docs/desktop.md) | 桌面运行、支持范围与当前交付状态 |
| [DSH 插件接入](docs/PLUGIN.zh.md) | 通过 DeepSeek Harness 连接与使用 |
| [验证记录](.agent-workbench/verification/README.md) | 已验证能力与实际验收边界 |
| [展示素材说明](docs/readme-media.md) | 封面来源、示例内容和功能图对应关系 |


<a id="ecosystem"></a>

## 让创作继续

[视觉创作工坊](https://github.com/future-props-lab/visual-workshop) · [视频剪辑工坊](https://github.com/future-props-lab/video-editor) · [演示工坊](https://github.com/future-props-lab/presentation-workshop) · [思绪工坊](https://github.com/future-props-lab/thought-workshop) · [Galgame 工坊](https://github.com/future-props-lab/galgame-workshop)

公共能力：[FPL Core](https://github.com/future-props-lab/fpl-core) · 整套项目：[未来道具研究所](https://github.com/future-props-lab/fpl-workspace)


目录与文件归档说明见[目录导航](.agent-workbench/structure.md)。
