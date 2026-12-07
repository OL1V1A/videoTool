package main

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
	gort "runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// CREATE_NO_WINDOW 让子进程（ffmpeg / powershell 等控制台程序）在后台运行，
// 不弹出黑色控制台窗口。仅 Windows 生效。
const CREATE_NO_WINDOW = 0x08000000

// hideWindow 给命令设置“无窗口”创建标志，避免运行时弹出控制台黑框。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: CREATE_NO_WINDOW}
}

// App 结构体，绑定到前端供 JS 调用
type App struct {
	ctx     context.Context
	ffmpeg  string
	ffprobe string

	// 屏幕录像相关
	recMu       sync.Mutex
	recCmd      *exec.Cmd
	recStdin    io.WriteCloser
	recStart    time.Time
	recDone     chan struct{}
	recErr      string // 捕获的 ffmpeg 标准错误输出
	recFinished bool   // 是否已发出结束事件，避免重复

	// 批量音乐转换进度：按已完成文件数换算整体进度
	batchDone  int
	batchTotal int
}

// NewApp 创建应用实例
func NewApp() *App {
	return &App{}
}

// emit 安全地推送前端事件：无 Wails 上下文（如命令行/测试环境）时静默跳过。
func (a *App) emit(name string, data ...interface{}) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, name, data...)
}

// emitProgress 推送进度。批量转换时把单个文件的 0~100 换算成整体进度。
func (a *App) emitProgress(pct float64) {
	if a.batchTotal > 0 {
		pct = (float64(a.batchDone) + pct/100) / float64(a.batchTotal) * 100
		if pct > 100 {
			pct = 100
		}
	}
	a.emit("progress", pct)
}

// startup 在窗口启动后调用，解析 ffmpeg / ffprobe 路径
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.ffmpeg = a.findBin("ffmpeg")
	a.ffprobe = a.findBin("ffprobe")
}

// findBin 查找可执行文件：优先内置（go:embed 释放），其次程序同级目录（兼容旧版随包分发），最后系统 PATH。
// 内置版本随 exe 一起分发，用户机器无需预装 ffmpeg。
func (a *App) findBin(name string) string {
	if dir, err := extractBundled(); err == nil {
		cand := filepath.Join(dir, name+".exe")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), name+".exe")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if p, err := exec.LookPath(name + ".exe"); err == nil {
		return p
	}
	return ""
}

func (a *App) ensureFFmpeg() string {
	if a.ffmpeg == "" {
		a.ffmpeg = a.findBin("ffmpeg")
	}
	return a.ffmpeg
}

func (a *App) ensureFFprobe() string {
	if a.ffprobe == "" {
		a.ffprobe = a.findBin("ffprobe")
	}
	return a.ffprobe
}

// Status 返回 ffmpeg / ffprobe 的状态，供前端展示
func (a *App) Status() map[string]interface{} {
	return map[string]interface{}{
		"ffmpeg":      a.ensureFFmpeg() != "",
		"ffprobe":     a.ensureFFprobe() != "",
		"ffmpegPath":  a.ensureFFmpeg(),
		"ffprobePath": a.ensureFFprobe(),
	}
}

// ---------------- 硬件加速（GPU 编码）检测 ----------------

// detectGPUs 检测已安装的 GPU（仅 Windows 平台）。
// 优先使用 PowerShell（Get-CimInstance），回退 wmic（wmic 在新版 Windows 已被弃用）。
// 两个命令都加超时保护，避免阻塞界面。
func (a *App) detectGPUs() []string {
	if gort.GOOS != "windows" {
		return nil
	}

	psCmd := "Get-CimInstance -ClassName Win32_VideoController | Select-Object -ExpandProperty Name"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", psCmd)
	hideWindow(cmd)
	if out, err := cmd.Output(); err == nil {
		if gpus := parseGPUs(string(out)); len(gpus) > 0 {
			return gpus
		}
	}

	// 回退 wmic
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	cmd2 := exec.CommandContext(ctx2, "wmic", "path", "win32_VideoController", "get", "name")
	hideWindow(cmd2)
	if out, err := cmd2.Output(); err == nil {
		if gpus := parseGPUs(string(out)); len(gpus) > 0 {
			return gpus
		}
	}
	return nil
}

// parseGPUs 解析 wmic / PowerShell 输出的 GPU 名称列表
func parseGPUs(text string) []string {
	var gpus []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.EqualFold(line, "Name") {
			continue
		}
		gpus = append(gpus, line)
	}
	return gpus
}

// containsAny 判断列表中是否包含任意一个关键字（忽略大小写）
func containsAny(list []string, needles ...string) bool {
	for _, s := range list {
		ls := strings.ToLower(s)
		for _, n := range needles {
			if strings.Contains(ls, strings.ToLower(n)) {
				return true
			}
		}
	}
	return false
}

// hwQualityQP 把 x264 的 CRF 语义换算成硬件编码器的 QP / CQ 标度。
// 二者不是同一把尺子：直接把 CRF 23 当作硬件 QP 23 会得到远高于目标
// 的质量，文件成倍变大。经验偏移：NVENC 的 -cq 与 CRF 接近，AMF/QSV
// 的 QP 标度约等于 CRF + 5（CRF 23 ≈ QP 28）。
func hwQualityQP(crf int, encoder string) int {
	if crf <= 0 {
		crf = 23
	}
	qp := crf + 5
	if strings.Contains(encoder, "nvenc") {
		qp = crf + 2
	}
	if qp < 0 {
		qp = 0
	}
	if qp > 51 {
		qp = 51
	}
	return qp
}

// hwRateControlCQ 恒定质量模式：NVENC 用 VBR+CQ，QSV 用 ICQ。
// AMF 的 QVBR 在此仅用于「体积优先」模式——它吞吐只有约 1x 实时，默认不走这里。
// 另外 AMF 质量型 RC 必须使用原生 nv12 输入，传 yuv420p 会让 Init() 返回 error 4。
func hwRateControlCQ(encoder string, crf int) []string {
	qp := strconv.Itoa(hwQualityQP(crf, encoder))
	switch {
	case strings.Contains(encoder, "nvenc"):
		return []string{"-rc", "vbr", "-cq", qp, "-b:v", "0", "-pix_fmt", "yuv420p"}
	case strings.Contains(encoder, "qsv"):
		// QSV 原生使用 nv12，指定 yuv420p 会触发一次多余的自动格式转换
		return []string{"-global_quality", qp, "-look_ahead", "1", "-pix_fmt", "nv12"}
	case strings.Contains(encoder, "amf"):
		return []string{"-rc", "qvbr", "-qvbr_quality_level", qp,
			"-usage", "transcoding", "-quality", "quality", "-pix_fmt", "nv12"}
	default:
		return []string{"-pix_fmt", "yuv420p"}
	}
}

// hwRateControlVBR 目标码率模式：体积可精确控制，配合峰值码率与缓冲区。
// AMF 的 vbr_peak 实测约 8x 实时，是速度优先模式的推荐实现。
func hwRateControlVBR(encoder string, kbps int) []string {
	if kbps <= 0 {
		kbps = 2500
	}
	b := strconv.Itoa(kbps) + "k"
	maxrate := strconv.Itoa(kbps*3/2) + "k"
	bufsize := strconv.Itoa(kbps*2) + "k"
	switch {
	case strings.Contains(encoder, "nvenc"):
		return []string{"-rc", "vbr", "-b:v", b, "-maxrate", maxrate,
			"-bufsize", bufsize, "-pix_fmt", "yuv420p"}
	case strings.Contains(encoder, "qsv"):
		return []string{"-b:v", b, "-maxrate", maxrate, "-bufsize", bufsize,
			"-look_ahead", "1", "-pix_fmt", "nv12"}
	case strings.Contains(encoder, "amf"):
		// 原生 nv12 避免初始化失败；quality=speed 在码率给足时几乎不损画质，但吞吐更高
		return []string{"-rc", "vbr_peak", "-b:v", b, "-maxrate", maxrate,
			"-bufsize", bufsize, "-usage", "transcoding", "-quality", "speed", "-pix_fmt", "nv12"}
	default:
		return []string{"-b:v", b, "-pix_fmt", "yuv420p"}
	}
}

// hwRateControl 兼容旧调用点：AMF 走快速的 vbr_peak 自动码率，其余保持恒定质量。
func hwRateControl(encoder string, q int) []string {
	if strings.Contains(encoder, "amf") {
		return hwRateControlVBR(encoder, estimateTargetBitrate(nil, q))
	}
	return hwRateControlCQ(encoder, q)
}

// estimateTargetBitrate 按分辨率、帧率与压缩强度估算 VBR 目标码率(kbps)。
// 基准：1080p30 / CRF23 ≈ 5.3Mbps；60fps 的码率需求约翻倍。
func estimateTargetBitrate(info *VideoInfo, crf int) int {
	w, h := 1920, 1080
	fps := 30.0
	if info != nil {
		if info.Width > 0 && info.Height > 0 {
			w, h = info.Width, info.Height
		}
		if info.Fps > 0 {
			fps = info.Fps
		}
	}
	if crf <= 0 {
		crf = 23
	}
	factor := 1.0 + float64(23-crf)*0.09
	if factor > 2.2 {
		factor = 2.2
	}
	if factor < 0.4 {
		factor = 0.4
	}
	// 必须按真实帧率估算：60fps 若按 30fps 算会把码率砍半，画质明显下降。
	// 系数 0.085 经实测与 AMF 自适应 QVBR 的平均码率接近。
	kbps := int(float64(w*h) * fps * 0.085 * factor / 1000)
	// 不高于源码率的 80%，避免把已经很小的视频反而压大
	if info != nil && info.Bitrate > 0 {
		if capK := int(info.Bitrate / 1000 * 80 / 100); capK > 300 && kbps > capK {
			kbps = capK
		}
	}
	if kbps < 300 {
		kbps = 300
	}
	if kbps > 40000 {
		kbps = 40000
	}
	return kbps
}

// hwArgs 按用户选择生成硬件编码参数。
// mode: cq=速度优先(自动码率)；qvbr=体积优先(较慢)；vbr=手动目标码率。
func hwArgs(encoder string, crf int, mode string, bitrate int, info *VideoInfo) []string {
	if mode == "qvbr" {
		// 体积优先：AMF 使用自适应 QVBR，其他厂商沿用各自恒定质量实现
		return hwRateControlCQ(encoder, crf)
	}
	if strings.Contains(encoder, "amf") {
		// AMF 的 QVBR 吞吐仅约 1x；默认与 cq 模式都走 vbr_peak 自动码率，
		// 画质档位相当但快 6~8 倍。只有 vbr 模式才采用用户指定的码率。
		k := estimateTargetBitrate(info, crf)
		if mode == "vbr" && bitrate > 0 {
			k = bitrate
		}
		return hwRateControlVBR(encoder, k)
	}
	if mode == "vbr" {
		k := bitrate
		if k <= 0 {
			k = estimateTargetBitrate(info, crf)
		}
		return hwRateControlVBR(encoder, k)
	}
	return hwRateControlCQ(encoder, crf)
}

// cpuThreadArgs 返回 CPU 软件编码的线程参数。
// n=0（默认）时不传 -threads，由 ffmpeg/libx264 自动决定线程数；
// 显式线程数仅接受 1/2/4/6/8，其他值一律按自动处理。
func cpuThreadArgs(n int) []string {
	switch n {
	case 1, 2, 4, 6, 8:
		return []string{"-threads", strconv.Itoa(n)}
	default:
		return nil
	}
}

// effectiveBitrate 决定 VBR 模式实际使用的目标码率：
// 优先使用「目标码率」输入框，其次沿用已有的「视频码率」输入框。
func effectiveBitrate(mode string, hwBitrate, vBitrate int) int {
	if mode != "vbr" {
		return hwBitrate
	}
	if hwBitrate > 0 {
		return hwBitrate
	}
	return vBitrate
}

// DetectHardware 检测系统 GPU 与 ffmpeg 可用的硬件编码器。
// 返回的 encoders 中 available 表示是否检测到对应厂商的 GPU。
func (a *App) DetectHardware() map[string]interface{} {
	gpus := a.detectGPUs()
	encoders := []map[string]string{}

	addEnc := func(name, label string) {
		available := true
		if len(gpus) > 0 {
			switch {
			case strings.Contains(name, "nvenc"):
				available = containsAny(gpus, "NVIDIA")
			case strings.Contains(name, "qsv"):
				available = containsAny(gpus, "Intel")
			case strings.Contains(name, "amf"):
				available = containsAny(gpus, "AMD", "Radeon")
			}
		}
		encoders = append(encoders, map[string]string{
			"value":     name,
			"label":     label,
			"available": strconv.FormatBool(available),
		})
	}

	if fp := a.ensureFFmpeg(); fp != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, fp, "-hide_banner", "-encoders")
		hideWindow(cmd)
		out, _ := cmd.Output()
		text := string(out)
		if strings.Contains(text, "h264_nvenc") {
			addEnc("h264_nvenc", "NVIDIA H.264 (NVENC)")
		}
		if strings.Contains(text, "hevc_nvenc") {
			addEnc("hevc_nvenc", "NVIDIA HEVC/H.265 (NVENC)")
		}
		if strings.Contains(text, "h264_qsv") {
			addEnc("h264_qsv", "Intel H.264 (QSV)")
		}
		if strings.Contains(text, "hevc_qsv") {
			addEnc("hevc_qsv", "Intel HEVC/H.265 (QSV)")
		}
		if strings.Contains(text, "h264_amf") {
			addEnc("h264_amf", "AMD H.264 (AMF)")
		}
		if strings.Contains(text, "hevc_amf") {
			addEnc("hevc_amf", "AMD HEVC/H.265 (AMF)")
		}
	}

	return map[string]interface{}{
		"gpus":     gpus,
		"encoders": encoders,
	}
}

// ---------------- 文件选择对话框 ----------------

// SelectInputFile 选择视频文件
func (a *App) SelectInputFile() string {
	result, _ := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择视频文件",
		Filters: []runtime.FileFilter{
			{DisplayName: "视频文件 (*.mp4;*.mov;*.mkv;*.avi;*.flv;*.webm;*.wmv;*.mpeg;*.mpg)", Pattern: "*.mp4;*.mov;*.mkv;*.avi;*.flv;*.webm;*.wmv;*.mpeg;*.mpg"},
		},
	})
	return result
}

// SelectAudioFile 选择音频文件
func (a *App) SelectAudioFile() string {
	result, _ := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择音频文件",
		Filters: []runtime.FileFilter{
			{DisplayName: "音频文件 (*.mp3;*.aac;*.m4a;*.wav;*.flac;*.ogg;*.opus)", Pattern: "*.mp3;*.aac;*.m4a;*.wav;*.flac;*.ogg;*.opus"},
		},
	})
	return result
}

// SelectOutputFile 选择输出文件保存位置
func (a *App) SelectOutputFile(defaultName string) string {
	result, _ := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "选择输出文件",
		DefaultFilename: defaultName,
	})
	return result
}

// ShowInfo 弹出信息对话框
func (a *App) ShowInfo(title, message string) {
	runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
		Type:    runtime.InfoDialog,
		Title:   title,
		Message: message,
	})
}

// ---------------- 视频信息 ----------------

// VideoInfo 视频基本信息
type VideoInfo struct {
	Path       string  `json:"path"`
	Format     string  `json:"format"`
	Duration   float64 `json:"duration"` // 秒
	SizeBytes  int64   `json:"sizeBytes"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	VideoCodec string  `json:"videoCodec"`
	AudioCodec string  `json:"audioCodec"`
	Bitrate    int64   `json:"bitrate"` // bps
	Fps        float64 `json:"fps"`     // 帧率，用于按帧率估算目标码率
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType    string `json:"codec_type"`
		CodecName    string `json:"codec_name"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		RFrameRate   string `json:"r_frame_rate"`
		Duration     string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration   string `json:"duration"`
		Size       string `json:"size"`
		BitRate    string `json:"bit_rate"`
		FormatName string `json:"format_name"`
	} `json:"format"`
}

// parseFrameRate 解析 ffprobe 的帧率字符串（如 "60/1"、"30000/1001" 或 "59.87"）。
func parseFrameRate(s string) float64 {
	if s == "" || s == "0/0" {
		return 0
	}
	if parts := strings.Split(s, "/"); len(parts) == 2 {
		num, e1 := strconv.ParseFloat(parts[0], 64)
		den, e2 := strconv.ParseFloat(parts[1], 64)
		if e1 == nil && e2 == nil && den > 0 {
			return num / den
		}
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// GetVideoInfo 使用 ffprobe 读取视频信息
func (a *App) GetVideoInfo(path string) (*VideoInfo, error) {
	fp := a.ensureFFprobe()
	if fp == "" {
		return nil, errors.New("未找到 ffprobe，无法读取视频信息（请确保 ffmpeg 已安装并位于程序目录或系统 PATH）")
	}

	cmd := exec.Command(fp, "-v", "quiet", "-print_format", "json",
		"-show_format", "-show_streams", path)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("读取视频信息失败: %v", err)
	}

	var probe ffprobeOutput
	if err := json.Unmarshal(out, &probe); err != nil {
		return nil, fmt.Errorf("解析视频信息失败: %v", err)
	}

	info := &VideoInfo{Path: path, Format: probe.Format.FormatName}

	if d, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil {
		info.Duration = d
	}
	if s, err := strconv.ParseInt(probe.Format.Size, 10, 64); err == nil {
		info.SizeBytes = s
	}
	if b, err := strconv.ParseInt(probe.Format.BitRate, 10, 64); err == nil {
		info.Bitrate = b
	}

	for _, s := range probe.Streams {
		switch s.CodecType {
		case "video":
			if info.VideoCodec == "" {
				info.VideoCodec = s.CodecName
				info.Width = s.Width
				info.Height = s.Height
				info.Fps = parseFrameRate(s.AvgFrameRate)
				if info.Fps <= 0 {
					info.Fps = parseFrameRate(s.RFrameRate)
				}
			}
		case "audio":
			if info.AudioCodec == "" {
				info.AudioCodec = s.CodecName
			}
		}
	}
	return info, nil
}

// AudioInfo 音频基本信息（供「音频替换」时间条使用）
type AudioInfo struct {
	Path     string  `json:"path"`
	Duration float64 `json:"duration"` // 秒
}

// ffprobe 的原始输出（含 format 层信息）
type ffprobeFormatOutput struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		Duration  string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// GetAudioInfo 使用 ffprobe 读取音频时长。
// 纯音频文件（mp3/aac/wav/flac/ogg/opus/m4a）的时长通常落在 format.duration；
// 某些容器只写在 stream.duration，故做两级兜底。
func (a *App) GetAudioInfo(path string) (*AudioInfo, error) {
	if path == "" {
		return nil, errors.New("未提供音频文件")
	}
	fp := a.ensureFFprobe()
	if fp == "" {
		return nil, errors.New("未找到 ffprobe，无法读取音频时长")
	}
	cmd := exec.Command(fp, "-v", "quiet", "-print_format", "json",
		"-show_format", "-show_streams", path)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("读取音频信息失败: %v", err)
	}
	var probe ffprobeFormatOutput
	if err := json.Unmarshal(out, &probe); err != nil {
		return nil, fmt.Errorf("解析音频信息失败: %v", err)
	}
	d := 0.0
	if probe.Format.Duration != "" {
		d, _ = strconv.ParseFloat(probe.Format.Duration, 64)
	}
	if d <= 0 {
		for _, s := range probe.Streams {
			if s.CodecType == "audio" && s.Duration != "" {
				d, _ = strconv.ParseFloat(s.Duration, 64)
				if d > 0 {
					break
				}
			}
		}
	}
	return &AudioInfo{Path: path, Duration: d}, nil
}

// ---------------- ffmpeg 执行与进度 ----------------

// runFFmpeg 执行 ffmpeg 命令并通过事件推送进度
// totalDuration <= 0 表示无法预估进度（前端显示不确定动画）
func (a *App) runFFmpeg(args []string, totalDuration float64) (string, error) {
	fp := a.ensureFFmpeg()
	if fp == "" {
		return "", errors.New("未找到 ffmpeg，无法处理（请确保 ffmpeg 已安装并位于程序目录或系统 PATH）")
	}

	fullArgs := append([]string{"-hide_banner", "-progress", "pipe:1", "-nostats"}, args...)
	cmd := exec.Command(fp, fullArgs...)
	hideWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return "", err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "out_time_ms=") {
			v := strings.TrimPrefix(line, "out_time_ms=")
			if ms, e := strconv.ParseFloat(v, 64); e == nil {
				if totalDuration > 0 {
					pct := ms / 1e6 / totalDuration * 100
					if pct > 100 {
						pct = 100
					}
					a.emitProgress(pct)
				} else {
					a.emitProgress(-1)
				}
			}
		}
	}

	if err := cmd.Wait(); err != nil {
		return stderrBuf.String(), fmt.Errorf("处理失败: %v\n%s", err, stderrBuf.String())
	}
	a.emitProgress(100)
	return stderrBuf.String(), nil
}

// isHWEncoder 判断编码器名是否为硬件编码器。
func isHWEncoder(name string) bool {
	return strings.Contains(name, "nvenc") || strings.Contains(name, "qsv") || strings.Contains(name, "amf")
}

// hwOnlyValueOpts 是硬件编码器专属、回退到软件编码时需要剥离的选项（均带一个取值）。
var hwOnlyValueOpts = map[string]bool{
	"-rc": true, "-cq": true, "-qvbr_quality_level": true,
	"-usage": true, "-quality": true, "-global_quality": true,
	"-look_ahead": true, "-maxrate": true, "-bufsize": true,
	"-b:v": true, "-pix_fmt": true, "-gpu": true,
}

// softwareFallbackArgs 把硬件编码命令改写成等价的 libx264 软件编码命令。
// 仅当参数中确实包含硬件视频编码器时才返回可用命令，否则返回 nil。
func softwareFallbackArgs(args []string) []string {
	hasHW := false
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-c:v" && isHWEncoder(args[i+1]) {
			hasHW = true
			break
		}
	}
	if !hasHW {
		return nil
	}
	out := make([]string, 0, len(args)+8)
	for i := 0; i < len(args); i++ {
		opt := args[i]
		if opt == "-c:v" && i+1 < len(args) && isHWEncoder(args[i+1]) {
			out = append(out, "-c:v", "libx264", "-crf", "23", "-preset", "medium", "-pix_fmt", "yuv420p")
			i++ // 跳过硬件编码器名
			continue
		}
		if hwOnlyValueOpts[opt] {
			i++ // 跳过该选项的取值
			continue
		}
		out = append(out, opt)
	}
	return out
}

// isHWInitFailure 判断失败是否属于硬件编码器初始化失败（驱动或参数不兼容），
// 这类失败可以通过改用软件编码来挽救。
func isHWInitFailure(stderr string) bool {
	keys := []string{
		"encoder->Init() failed", "Error while opening encoder",
		"Could not open encoder", "No NVENC capable devices",
		"Cannot load nvcuda", "OpenEncodeSessionEx failed",
		"MFX session", "Device creation failed", "No QSV",
	}
	for _, k := range keys {
		if strings.Contains(stderr, k) {
			return true
		}
	}
	return false
}

// runEncode 在 runFFmpeg 基础上增加硬件失败自动回退：
// 若 GPU 编码器初始化失败，自动改用 libx264 软件编码重试，避免任务直接失败。
func (a *App) runEncode(args []string, totalDuration float64) (string, error) {
	out, err := a.runFFmpeg(args, totalDuration)
	if err == nil {
		return out, nil
	}
	if !isHWInitFailure(out) {
		return out, err
	}
	fallback := softwareFallbackArgs(args)
	if fallback == nil {
		return out, err
	}
	a.emit("notice", "GPU 编码器初始化失败，已自动改用 CPU 软件编码继续处理")
	a.emit("progress", 0)
	out2, err2 := a.runFFmpeg(fallback, totalDuration)
	if err2 != nil {
		return out, fmt.Errorf("%v\n[自动回退到 CPU 软件编码仍然失败]\n%v", err, err2)
	}
	return out2, nil
}

// ---------------- 功能：格式转码 ----------------

// Transcode 格式转码
// vcodec / acodec: 编码器名称，传 "copy" 表示直接复制不重新编码
// resolution: 形如 "1280:720"，为空表示保持原分辨率
// hwEncoder: 硬件编码器名称（如 h264_nvenc），为空或 "off" 表示使用软件编码
func (a *App) Transcode(input, output, vcodec, acodec, resolution, hwEncoder string) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	args := []string{"-i", input}
	// 视频编码：优先使用硬件编码器，否则按选择的软件编码器
	if hwEncoder != "" && hwEncoder != "off" {
		args = append(args, "-c:v", hwEncoder)
		args = append(args, hwRateControl(hwEncoder, 23)...)
	} else if vcodec == "" || vcodec == "copy" {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args, "-c:v", vcodec)
		args = append(args, cpuThreadArgs(0)...)
	}
	if resolution != "" {
		args = append(args, "-vf", "scale="+resolution)
	}
	if acodec == "" || acodec == "copy" {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args, "-c:a", acodec)
	}
	args = append(args, "-y", output)

	info, _ := a.GetVideoInfo(input)
	total := 0.0
	if info != nil {
		total = info.Duration
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 功能：视频压缩 ----------------

// Compress 视频压缩（H.264 + CRF 控制质量，或硬件编码器）
// crf: 18(高质)~32(高压缩)，preset: 编码速度档，resolution: 目标分辨率(可空)
// hwEncoder: 硬件编码器名称，为空或 "off" 表示使用 CPU 软件编码
func (a *App) Compress(input, output string, crf int, preset, resolution, hwEncoder string) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	if crf <= 0 {
		crf = 23
	}
	if preset == "" {
		preset = "medium"
	}
	args := []string{"-i", input}
	if hwEncoder != "" && hwEncoder != "off" {
		// 硬件编码：质量值(CQ/QP)沿用 crf
		args = append(args, "-c:v", hwEncoder)
		args = append(args, hwRateControl(hwEncoder, crf)...)
	} else {
		args = append(args, "-c:v", "libx264", "-crf", strconv.Itoa(crf), "-preset", preset)
		args = append(args, cpuThreadArgs(0)...)
	}
	if resolution != "" {
		args = append(args, "-vf", "scale="+resolution)
	}
	args = append(args, "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-y", output)

	info, _ := a.GetVideoInfo(input)
	total := 0.0
	if info != nil {
		total = info.Duration
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 功能：片段截取 ----------------

// Trim 截取视频片段
// start: 起始时间(秒)，duration: 时长(秒，<=0 表示到结尾)，reencode: 是否重新编码
// hwEncoder: 硬件编码器名称，为空或 "off" 表示使用 CPU 软件编码
func (a *App) Trim(input, output string, start, duration float64, reencode bool, hwEncoder string) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	args := []string{"-ss", fmt.Sprintf("%.3f", start), "-i", input}
	if reencode {
		if hwEncoder != "" && hwEncoder != "off" {
			args = append(args, "-c:v", hwEncoder)
			args = append(args, hwRateControl(hwEncoder, 23)...)
			args = append(args, "-c:a", "aac")
		} else {
			args = append(args, "-c:v", "libx264", "-c:a", "aac")
			args = append(args, cpuThreadArgs(0)...)
		}
	} else {
		args = append(args, "-c", "copy")
	}
	if duration > 0 {
		args = append(args, "-t", fmt.Sprintf("%.3f", duration))
	}
	args = append(args, "-y", output)

	total := duration
	if total <= 0 {
		total = 0
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ExtractFrame 提取静帧（截图）为图片
func (a *App) ExtractFrame(input, output string, timestamp float64) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	args := []string{"-ss", fmt.Sprintf("%.3f", timestamp), "-i", input,
		"-frames:v", "1", "-q:v", "2", "-y", output}
	_, err := a.runEncode(args, 0)
	return output, err
}

// ---------------- 功能：音轨替换 ----------------

// ReplaceAudio 音轨替换 / 移除
// audioPath: 新音频文件；removeAudio=true 时仅移除原音轨（静音）
func (a *App) ReplaceAudio(videoPath, audioPath, output string, removeAudio bool) (string, error) {
	if videoPath == "" || output == "" {
		return "", errors.New("请输入视频文件和输出路径")
	}
	args := []string{"-i", videoPath}
	if removeAudio {
		args = append(args, "-an", "-c:v", "copy")
	} else {
		if audioPath == "" {
			return "", errors.New("请选择要替换的音频文件")
		}
		args = append(args, "-i", audioPath, "-map", "0:v:0", "-map", "1:a:0",
			"-c:v", "copy", "-c:a", "aac", "-shortest")
	}
	args = append(args, "-y", output)

	info, _ := a.GetVideoInfo(videoPath)
	total := 0.0
	if info != nil {
		total = info.Duration
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 扩展选项结构体（供前端以对象方式传入）----------------

// TranscodeOpts 转码扩展选项
type TranscodeOpts struct {
	VCodec     string  `json:"vcodec"`
	ACodec     string  `json:"acodec"`
	Resolution string  `json:"resolution"`
	Format     string  `json:"format"`
	HW         string  `json:"hw"`
	VBitrate   int     `json:"vbitrate"` // kbps，0=默认
	ABitrate   int     `json:"abitrate"`
	Fps        float64 `json:"fps"`
	Rotate     int     `json:"rotate"`     // 0/90/180/270
	Crop       string  `json:"crop"`       // "宽:高:x:y"
	ColorSpace string  `json:"colorspace"` // "709" / "srgb"，默认 709
	ColorRange string  `json:"colorrange"` // "full" / "limited"，默认 full
	Threads    int     `json:"threads"`    // CPU 软件编码线程数，0=自动（默认）
	HWMode     string  `json:"hwMode"`     // "cq" 速度优先 / "qvbr" 体积优先 / "vbr" 目标码率
	HWBitrate  int     `json:"hwBitrate"`  // 目标码率 kbps，0=自动估算
}

// CompressOpts 压缩扩展选项
type CompressOpts struct {
	Crf        int     `json:"crf"`
	Preset     string  `json:"preset"`
	Resolution string  `json:"resolution"`
	HW         string  `json:"hw"`
	ABitrate   int     `json:"abitrate"`
	Fps        float64 `json:"fps"`
	ColorSpace string  `json:"colorspace"` // "709" / "srgb"，默认 709
	ColorRange string  `json:"colorrange"` // "full" / "limited"，默认 full
	Threads    int     `json:"threads"`    // CPU 软件编码线程数，0=自动（默认）
	HWMode     string  `json:"hwMode"`     // "cq" 速度优先 / "qvbr" 体积优先 / "vbr" 目标码率
	HWBitrate  int     `json:"hwBitrate"`  // 目标码率 kbps，0=自动估算
	Format     string  `json:"format"`     // 输出封装格式：mp4/mkv/mov/avi/flv/webm，空=按输出路径扩展名
	AudioFile  string  `json:"audioFile"`  // 替换音频文件路径，空=保留原音轨
	AudioStart float64 `json:"audioStart"` // 选取音频片段起点（秒，精确到 0.1）
	AudioEnd   float64 `json:"audioEnd"`   // 选取音频片段终点（秒，0=到音频结尾）
	VideoStart float64 `json:"videoStart"` // 截取视频起点（秒，精确到 0.1）
	VideoEnd   float64 `json:"videoEnd"`   // 截取视频终点（秒，0=到视频结尾）
}

// TrimOpts 截取扩展选项
type TrimOpts struct {
	Start     float64 `json:"start"`
	Duration  float64 `json:"duration"`
	Reencode  bool    `json:"reencode"`
	HW        string  `json:"hw"`
	Crop      string  `json:"crop"`
	Threads   int     `json:"threads"`   // CPU 软件编码线程数，0=自动（默认）
	HWMode    string  `json:"hwMode"`    // "cq" 速度优先 / "qvbr" 体积优先 / "vbr" 目标码率
	HWBitrate int     `json:"hwBitrate"` // 目标码率 kbps，0=自动估算
}

// GifOpts 视频转 GIF 选项
type GifOpts struct {
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
	Width    int     `json:"width"`
	Fps      int     `json:"fps"`
	Optimize bool    `json:"optimize"` // 调色板优化（画质更好）
	Loop     int     `json:"loop"`     // 0=无限循环
}

// MergeOpts 视频合并选项
type MergeOpts struct {
	Method     string `json:"method"` // "copy" 快速拼接 / "reencode" 重编码拼接
	Format     string `json:"format"`
	VCodec     string `json:"vcodec"`
	ACodec     string `json:"acodec"`
	Resolution string `json:"resolution"`
	HW         string `json:"hw"`
	Threads    int    `json:"threads"`   // CPU 软件编码线程数，0=自动（默认）
	HWMode     string `json:"hwMode"`    // "cq" 速度优先 / "qvbr" 体积优先 / "vbr" 目标码率
	HWBitrate  int    `json:"hwBitrate"` // 目标码率 kbps，0=自动估算
}

// RecordOpts 屏幕录像选项
type RecordOpts struct {
	Source      string `json:"source"`      // "desktop" 全屏 / "region" 区域 / "window" 窗口
	WindowTitle string `json:"windowTitle"` // 窗口录制时的窗口标题
	OffsetX     int    `json:"offsetX"`
	OffsetY     int    `json:"offsetY"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Fps         int    `json:"fps"`
	Quality     string `json:"quality"`     // "" 自定义 / "high" / "medium" / "low"
	AudioDevice string `json:"audioDevice"` // ""=不录音
	VCodec      string `json:"vcodec"`
	VBitrate    int    `json:"vbitrate"` // kbps
	Threads     int    `json:"threads"`  // CPU 软件编码线程数，0=自动（默认）
}

// rotateFilter 将角度转换为 ffmpeg 视频滤镜
func rotateFilter(r int) string {
	switch r {
	case 90:
		return "transpose=1"
	case 180:
		return "hflip,vflip"
	case 270:
		return "transpose=2"
	default:
		return ""
	}
}

// colorArgs 根据色彩空间/色彩范围返回 ffmpeg 输出色彩参数。
// 色彩空间：709 使用 BT.709 全套；srgb 使用 BT.709 基色 + sRGB 传输特性(iec61966-2-1)。
// 色彩范围：full 对应 pc（0-255），limited 对应 tv（16-235）。默认 709 / full。
func colorArgs(colorspace, colorrange string) []string {
	var out []string
	switch colorspace {
	case "srgb":
		out = append(out, "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "iec61966-2-1")
	case "709", "":
		out = append(out, "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709")
	}
	switch colorrange {
	case "limited":
		out = append(out, "-color_range", "tv")
	case "full", "":
		out = append(out, "-color_range", "pc")
	}
	return out
}

// ---------------- 功能：格式转码（扩展）----------------

// TranscodeEx 格式转码（支持码率/帧率/旋转/裁剪等更多选项）
func (a *App) TranscodeEx(input, output string, o TranscodeOpts) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	info, _ := a.GetVideoInfo(input)
	args := []string{"-i", input}
	vf := []string{}
	if o.Crop != "" {
		vf = append(vf, "crop="+o.Crop)
	}
	if rf := rotateFilter(o.Rotate); rf != "" {
		vf = append(vf, rf)
	}
	if o.HW != "" && o.HW != "off" {
		args = append(args, "-c:v", o.HW)
		// VBR 模式下沿用「视频码率」输入框作为目标码率；未填则自动估算
		args = append(args, hwArgs(o.HW, 23, o.HWMode, effectiveBitrate(o.HWMode, o.HWBitrate, o.VBitrate), info)...)
	} else if o.VCodec == "" || o.VCodec == "copy" {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args, "-c:v", o.VCodec)
		args = append(args, cpuThreadArgs(o.Threads)...)
		if o.VBitrate > 0 {
			args = append(args, "-b:v", strconv.Itoa(o.VBitrate)+"k")
		}
	}
	if o.Resolution != "" {
		vf = append(vf, "scale="+o.Resolution)
	}
	if len(vf) > 0 {
		args = append(args, "-vf", strings.Join(vf, ","))
	}
	if o.Fps > 0 {
		args = append(args, "-r", strconv.FormatFloat(o.Fps, 'f', -1, 64))
	}
	if o.ACodec == "" || o.ACodec == "copy" {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args, "-c:a", o.ACodec)
		if o.ABitrate > 0 {
			args = append(args, "-b:a", strconv.Itoa(o.ABitrate)+"k")
		}
	}
	args = append(args, colorArgs(o.ColorSpace, o.ColorRange)...)
	args = append(args, "-y", output)

	total := 0.0
	if info != nil {
		total = info.Duration
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 功能：视频压缩（扩展）----------------

// CompressEx 视频压缩（支持音频码率/帧率）
// containerCodecs 各输出封装格式对应的视频/音频编码器。
// webm 容器不兼容 H.264/AAC，必须用 VP9/VP8 + Opus/Vorbis；其余容器用 H.264 + AAC。
func containerCodecs(format string) (string, string) {
	switch strings.ToLower(format) {
	case "webm":
		return "libvpx-vp9", "libopus"
	default: // mp4 / mkv / mov / avi / flv / ts
		return "h264", "aac"
	}
}

// CompressEx 视频压缩（扩展）：支持 CUDA/QSV/AMF 硬件编码、CPU 线程数、
// 输出封装格式转换（mp4/mkv/mov/avi/flv/webm）以及音轨替换（可截取音频片段）。
func (a *App) CompressEx(input, output string, o CompressOpts) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	if o.Crf <= 0 {
		o.Crf = 23
	}
	if o.Preset == "" {
		o.Preset = "medium"
	}
	info, _ := a.GetVideoInfo(input)

	// 1) 输出封装格式：以用户显式选择为准，否则按输出路径扩展名推断。
	format := strings.ToLower(strings.TrimPrefix(o.Format, "."))
	if format == "" {
		format = strings.ToLower(strings.TrimPrefix(filepath.Ext(output), "."))
	}
	vCodec, aCodec := containerCodecs(format)

	// 2) 视频截取：可选截取 [VideoStart, VideoEnd] 片段。
	// -ss/-t 放在视频 -i 前作为输入选项，既精确又快速（无需从开头逐帧解码）。
	segStart := 0.0
	if o.VideoStart > 0 {
		segStart = o.VideoStart
	}
	segDur := 0.0
	if o.VideoEnd > o.VideoStart {
		segDur = o.VideoEnd - o.VideoStart
	}
	args := []string{}
	if segStart > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.1f", segStart))
	}
	if segDur > 0 {
		args = append(args, "-t", fmt.Sprintf("%.1f", segDur))
	}
	args = append(args, "-i", input)

	// 3) 音轨替换：可选截取 [AudioStart, AudioEnd] 片段。
	// -ss/-t 放在第二个 -i 前只作用于音频输入；apad + shortest 保证视频时长不被音频截断。
	if o.AudioFile != "" {
		if o.AudioStart < 0 {
			o.AudioStart = 0
		}
		if o.AudioStart > 0 {
			args = append(args, "-ss", fmt.Sprintf("%.1f", o.AudioStart))
		}
		if o.AudioEnd > o.AudioStart {
			args = append(args, "-t", fmt.Sprintf("%.1f", o.AudioEnd-o.AudioStart))
		}
		args = append(args, "-i", o.AudioFile, "-map", "0:v:0", "-map", "1:a:0", "-af", "apad")
	}

	// 4) 视频编码：webm 强制 VP9（忽略硬件/CRF 参数），其余按硬件或 libx264。
	if vCodec == "libvpx-vp9" {
		args = append(args, "-c:v", "libvpx-vp9", "-b:v", "0", "-crf", strconv.Itoa(o.Crf+10),
			"-deadline", "good", "-cpu-used", "5", "-row-mt", "1")
	} else if o.HW != "" && o.HW != "off" {
		args = append(args, "-c:v", o.HW)
		// 把 CRF 换算成硬件 QP，并按用户选择走恒定质量 / 目标码率
		args = append(args, hwArgs(o.HW, o.Crf, o.HWMode, o.HWBitrate, info)...)
	} else {
		args = append(args, "-c:v", "libx264", "-crf", strconv.Itoa(o.Crf), "-preset", o.Preset)
		args = append(args, cpuThreadArgs(o.Threads)...)
	}
	if o.Resolution != "" {
		args = append(args, "-vf", "scale="+o.Resolution)
	}
	if o.Fps > 0 {
		args = append(args, "-r", strconv.FormatFloat(o.Fps, 'f', -1, 64))
	}
	args = append(args, "-c:a", aCodec)
	if o.ABitrate > 0 {
		args = append(args, "-b:a", strconv.Itoa(o.ABitrate)+"k")
	} else if aCodec == "libopus" {
		args = append(args, "-b:a", "96k")
	} else {
		args = append(args, "-b:a", "128k")
	}
	if vCodec != "libvpx-vp9" {
		args = append(args, colorArgs(o.ColorSpace, o.ColorRange)...)
	}
	args = append(args, "-shortest")
	if format == "mp4" || format == "mov" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-y", output)

	// 进度总时长按截取后的视频片段计算
	total := 0.0
	if info != nil {
		total = info.Duration
		if segStart > 0 {
			total -= segStart
		}
		if segDur > 0 && segDur < total {
			total = segDur
		}
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 功能：片段截取（扩展）----------------

// TrimEx 截取视频片段（支持裁剪）
func (a *App) TrimEx(input, output string, o TrimOpts) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	info, _ := a.GetVideoInfo(input)
	args := []string{"-ss", fmt.Sprintf("%.3f", o.Start), "-i", input}
	if o.Reencode {
		vf := []string{}
		if o.Crop != "" {
			vf = append(vf, "crop="+o.Crop)
		}
		if o.HW != "" && o.HW != "off" {
			args = append(args, "-c:v", o.HW)
			args = append(args, hwArgs(o.HW, 23, o.HWMode, o.HWBitrate, info)...)
		} else {
			args = append(args, "-c:v", "libx264")
			args = append(args, cpuThreadArgs(o.Threads)...)
		}
		if len(vf) > 0 {
			args = append(args, "-vf", strings.Join(vf, ","))
		}
		args = append(args, "-c:a", "aac")
	} else {
		args = append(args, "-c", "copy")
	}
	if o.Duration > 0 {
		args = append(args, "-t", fmt.Sprintf("%.3f", o.Duration))
	}
	args = append(args, "-y", output)

	total := o.Duration
	if total <= 0 {
		total = 0
	}
	_, err := a.runEncode(args, total)
	return output, err
}

// ---------------- 功能：视频转 GIF ----------------

// VideoToGif 将视频片段转换为 GIF（可选调色板优化与缩放）
func (a *App) VideoToGif(input, output string, o GifOpts) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请输入文件和输出路径")
	}
	if a.ensureFFmpeg() == "" {
		return "", errors.New("未找到 ffmpeg，无法处理")
	}
	if o.Start < 0 {
		o.Start = 0
	}
	fps := o.Fps
	if fps <= 0 {
		fps = 10
	}
	width := o.Width
	scalePart := ""
	if width > 0 {
		scalePart = fmt.Sprintf("scale=%d:-1:flags=lanczos", width)
	}
	filterBase := "fps=" + strconv.Itoa(fps)
	if scalePart != "" {
		filterBase += "," + scalePart
	}

	if o.Optimize {
		// 两遍：先生成调色板，再用调色板合成，画质更好
		palette := filepath.Join(os.TempDir(), "vgif_palette.png")
		pf := []string{"-ss", fmt.Sprintf("%.3f", o.Start), "-i", input}
		if o.Duration > 0 {
			pf = append(pf, "-t", fmt.Sprintf("%.3f", o.Duration))
		}
		pf = append(pf, "-vf", filterBase, "-y", palette)
		if _, err := a.runEncode(pf, o.Duration); err != nil {
			return "", err
		}
		gf := []string{"-ss", fmt.Sprintf("%.3f", o.Start), "-i", input, "-i", palette}
		if o.Duration > 0 {
			gf = append(gf, "-t", fmt.Sprintf("%.3f", o.Duration))
		}
		gf = append(gf, "-lavfi", filterBase+"[x];[1:v][x]paletteuse", "-y", output)
		if _, err := a.runEncode(gf, o.Duration); err != nil {
			return "", err
		}
		return output, nil
	}

	args := []string{"-ss", fmt.Sprintf("%.3f", o.Start), "-i", input}
	if o.Duration > 0 {
		args = append(args, "-t", fmt.Sprintf("%.3f", o.Duration))
	}
	args = append(args, "-vf", filterBase, "-loop", strconv.Itoa(o.Loop), "-y", output)
	if _, err := a.runEncode(args, o.Duration); err != nil {
		return "", err
	}
	return output, nil
}

// ---------------- 功能：批量截图 ----------------

// ExtractFrames 按固定间隔批量截取多张静帧
// outputPattern 形如 "C:/dir/thumb_%03d.png"
func (a *App) ExtractFrames(input, outputPattern string, interval float64, count int, width int) ([]string, error) {
	if input == "" || outputPattern == "" {
		return nil, errors.New("请输入文件和输出路径")
	}
	if interval <= 0 {
		interval = 1
	}
	if count <= 0 {
		count = 1
	}
	vf := fmt.Sprintf("fps=1/%g", interval)
	if width > 0 {
		vf += fmt.Sprintf(",scale=%d:-1", width)
	}
	args := []string{"-i", input, "-vf", vf, "-vframes", strconv.Itoa(count), "-y", outputPattern}
	if _, err := a.runEncode(args, 0); err != nil {
		return nil, err
	}
	return []string{outputPattern}, nil
}

// ---------------- 功能：视频合并 ----------------

// escapeConcatPath 将 Windows 路径转为 concat 列表可用格式（反斜杠转正斜杠）
func escapeConcatPath(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

// MergeVideos 合并多个视频
// method="copy" 使用 concat demuxer 快速拼接（要求编码/分辨率一致）；
// method="reencode" 重新编码拼接（兼容性最好）。
func (a *App) MergeVideos(inputs []string, output string, o MergeOpts) (string, error) {
	if len(inputs) < 2 {
		return "", errors.New("请至少选择 2 个视频文件")
	}
	if output == "" {
		return "", errors.New("请选择输出路径")
	}

	if o.Method == "copy" {
		tmp, err := os.CreateTemp("", "merge_*.txt")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		var sb strings.Builder
		for _, f := range inputs {
			sb.WriteString("file '" + escapeConcatPath(f) + "'\n")
		}
		if _, err := tmp.WriteString(sb.String()); err != nil {
			return "", err
		}
		tmp.Close()
		args := []string{"-f", "concat", "-safe", "0", "-i", tmp.Name(), "-c", "copy", "-y", output}
		if _, err := a.runEncode(args, 0); err != nil {
			return "", err
		}
		return output, nil
	}

	// 重新编码拼接
	args := []string{}
	for _, f := range inputs {
		args = append(args, "-i", f)
	}
	n := len(inputs)
	filter := ""
	for i := 0; i < n; i++ {
		filter += fmt.Sprintf("[%d:v][%d:a]", i, i)
	}
	filter += fmt.Sprintf("concat=n=%d:v=1:a=1[v][a]", n)
	args = append(args, "-filter_complex", filter, "-map", "[v]", "-map", "[a]")

	var firstInfo *VideoInfo
	if len(inputs) > 0 {
		firstInfo, _ = a.GetVideoInfo(inputs[0])
	}
	if o.HW != "" && o.HW != "off" {
		args = append(args, "-c:v", o.HW)
		args = append(args, hwArgs(o.HW, 23, o.HWMode, o.HWBitrate, firstInfo)...)
	} else if o.VCodec != "" && o.VCodec != "copy" {
		args = append(args, "-c:v", o.VCodec)
		args = append(args, cpuThreadArgs(o.Threads)...)
	} else {
		args = append(args, "-c:v", "libx264")
		args = append(args, cpuThreadArgs(o.Threads)...)
	}
	if o.Resolution != "" {
		args = append(args, "-vf", "scale="+o.Resolution)
	}
	if o.ACodec != "" && o.ACodec != "copy" {
		args = append(args, "-c:a", o.ACodec)
	} else {
		args = append(args, "-c:a", "aac")
	}
	args = append(args, "-y", output)
	if _, err := a.runEncode(args, 0); err != nil {
		return "", err
	}
	return output, nil
}

// ---------------- 功能：屏幕录像 ----------------

// ListAudioDevices 列出可用的 dshow 音频输入设备（用于麦克风录制）
func (a *App) ListAudioDevices() []string {
	fp := a.ensureFFmpeg()
	if fp == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fp, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	hideWindow(cmd)
	out, _ := cmd.CombinedOutput()
	text := string(out)
	var devs []string
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "(audio)") {
			if idx := strings.Index(line, "\""); idx >= 0 {
				rest := line[idx+1:]
				if end := strings.Index(rest, "\""); end >= 0 {
					name := rest[:end]
					if name != "" {
						devs = append(devs, name)
					}
				}
			}
		}
	}
	return devs
}

// WindowInfo 窗口信息（含屏幕物理像素坐标与尺寸，用于“按窗口录制”）
type WindowInfo struct {
	Title  string `json:"title"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ListWindows 列出当前有可见窗口标题的前台窗口及其屏幕位置/尺寸，
// 供“选窗口录制”使用。坐标为物理像素（已设 DPI Aware，与 gdigrab 坐标系一致）。
// 输出为 UTF-8 编码的 JSON 数组，避免中文标题在不同代码页下乱码。
func (a *App) ListWindows() []WindowInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	ps := `
$OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class Win32 {
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
}
"@
[Win32]::SetProcessDPIAware() | Out-Null
$list = @()
Get-Process | Where-Object { $_.MainWindowTitle -ne '' } | ForEach-Object {
  $r = New-Object Win32+RECT
  if ([Win32]::GetWindowRect($_.MainWindowHandle, [ref]$r)) {
    $w = $r.Right - $r.Left
    $h = $r.Bottom - $r.Top
    if ($w -gt 0 -and $h -gt 0) {
      $list += [PSCustomObject]@{title=$_.MainWindowTitle; x=$r.Left; y=$r.Top; width=$w; height=$h}
    }
  }
}
@($list) | ConvertTo-Json -Compress
`
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	hideWindow(cmd)
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf
	out, err := cmd.Output()
	if err != nil {
		// 即使退出码非零，仍尝试把已输出的内容当作 JSON 解析（部分警告会写 stderr 但不影响 stdout）
		runtime.LogErrorf(a.ctx, "ListWindows: powershell 退出错误=%v, stderr=%s", err, stderrBuf.String())
	}
	// 去除可能的前导 UTF-8 BOM（0xEF 0xBB 0xBF）
	if len(out) >= 3 && out[0] == 0xEF && out[1] == 0xBB && out[2] == 0xBF {
		out = out[3:]
	}
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil
	}
	var wins []WindowInfo
	if err := json.Unmarshal(out, &wins); err != nil {
		runtime.LogErrorf(a.ctx, "ListWindows: JSON 解析失败, raw=%q, err=%v", string(out), err)
		return nil
	}
	return wins
}

// applyRecPreset 根据画质预设填充默认帧率/码率（仅在用户未显式设置时生效）
func applyRecPreset(o *RecordOpts) {
	switch o.Quality {
	case "high":
		if o.Fps <= 0 {
			o.Fps = 60
		}
		if o.VBitrate <= 0 {
			o.VBitrate = 12000
		}
	case "medium":
		if o.Fps <= 0 {
			o.Fps = 30
		}
		if o.VBitrate <= 0 {
			o.VBitrate = 6000
		}
	case "low":
		if o.Fps <= 0 {
			o.Fps = 15
		}
		if o.VBitrate <= 0 {
			o.VBitrate = 2500
		}
	default:
		if o.Fps <= 0 {
			o.Fps = 30
		}
	}
}

// emitRecEnd 安全地只发出一次录制结束事件（避免就绪探针与完成监听重复触发）
func (a *App) emitRecEnd(ok bool, msg string) {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.recFinished {
		return
	}
	a.recFinished = true
	a.emit("recdone", map[string]interface{}{"ok": ok, "msg": msg})
}

// StartScreenRecord 开始屏幕录像（gdigrab），在后台运行并定时推送录制时长。
// 增加了：① 启动后 2 秒就绪探针，若 ffmpeg 已退出则立即把真实报错推给前端；
// ② 捕获 ffmpeg 的 stderr；③ 支持窗口录制与画质预设。
func (a *App) StartScreenRecord(output string, o RecordOpts) (string, error) {
	a.recMu.Lock()
	defer a.recMu.Unlock()
	if a.recCmd != nil && a.recCmd.Process != nil {
		return "", errors.New("已在录制中，请先停止当前录制")
	}
	if output == "" {
		return "", errors.New("请选择输出路径")
	}
	fp := a.ensureFFmpeg()
	if fp == "" {
		return "", errors.New("未找到 ffmpeg，无法录制")
	}
	applyRecPreset(&o)
	fps := o.Fps
	if fps <= 0 {
		fps = 30
	}

	// 构造 gdigrab 输入（全屏 / 区域 / 窗口）
	gd := []string{"-hide_banner", "-f", "gdigrab", "-framerate", strconv.Itoa(fps)}
	switch o.Source {
	case "window":
		// 关键修复：ffmpeg gdigrab 的 title= 在 Win10/11 DWM 下常退化为抓取整个桌面，
		// 因此改用 desktop 抓屏 + offset/video_size 精确裁剪到窗口矩形，稳定可靠。
		if o.Width <= 0 || o.Height <= 0 {
			return "", errors.New("未获取到窗口尺寸，请重新刷新窗口列表并选择窗口")
		}
		gd = append(gd, "-offset_x", strconv.Itoa(o.OffsetX), "-offset_y", strconv.Itoa(o.OffsetY),
			"-video_size", fmt.Sprintf("%dx%d", o.Width, o.Height), "-i", "desktop")
	case "region":
		if o.Width <= 0 || o.Height <= 0 {
			return "", errors.New("区域录制需要有效的宽高")
		}
		gd = append(gd, "-offset_x", strconv.Itoa(o.OffsetX), "-offset_y", strconv.Itoa(o.OffsetY),
			"-video_size", fmt.Sprintf("%dx%d", o.Width, o.Height), "-i", "desktop")
	default: // desktop
		gd = append(gd, "-i", "desktop")
	}
	args := gd

	if o.AudioDevice != "" {
		args = append(args, "-f", "dshow", "-i", "audio="+o.AudioDevice)
	}
	if o.VCodec != "" && o.VCodec != "libx264" {
		// 录屏已指定目标码率，硬件编码统一走 VBR，避免与 CQ 的 -b:v 0 冲突
		args = append(args, "-c:v", o.VCodec)
		args = append(args, hwRateControlVBR(o.VCodec, o.VBitrate)...)
	} else {
		args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p")
		args = append(args, cpuThreadArgs(o.Threads)...)
	}
	if o.VBitrate > 0 && (o.VCodec == "" || o.VCodec == "libx264") {
		args = append(args, "-b:v", strconv.Itoa(o.VBitrate)+"k")
	}
	if o.AudioDevice != "" {
		args = append(args, "-map", "0:v:0", "-map", "1:a:0", "-c:a", "aac", "-b:a", "192k")
	} else {
		args = append(args, "-map", "0:v:0")
	}
	args = append(args, "-y", output)

	cmd := exec.Command(fp, args...)
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动 ffmpeg 失败: %v", err)
	}
	a.recCmd = cmd
	a.recStdin = stdin
	a.recStart = time.Now()
	a.recDone = make(chan struct{})
	a.recErr = ""
	a.recFinished = false

	// 安全捕获 ffmpeg 标准错误输出（供失败诊断）
	go func() {
		buf := make([]byte, 4096)
		var sb strings.Builder
		for {
			n, rerr := stderrPipe.Read(buf)
			if n > 0 {
				sb.Write(buf[:n])
			}
			if rerr != nil {
				break
			}
		}
		a.recMu.Lock()
		a.recErr = sb.String()
		a.recMu.Unlock()
	}()

	// 定时推送录制时长
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.recDone:
				return
			case <-ticker.C:
				elapsed := time.Since(a.recStart).Seconds()
				a.emit("recprogress", elapsed)
			}
		}
	}()

	// 就绪探针：若 ffmpeg 在 2 秒内已退出，说明启动失败，立即上报真实报错
	go func() {
		time.Sleep(2 * time.Second)
		a.recMu.Lock()
		proc := a.recCmd
		alive := proc != nil && proc.ProcessState == nil
		errText := a.recErr
		a.recMu.Unlock()
		if !alive {
			a.emitRecEnd(false, "ffmpeg 启动失败或立即退出："+strings.TrimSpace(errText))
		}
	}()

	// 等待进程结束，判定成功与否
	go func() {
		cmd.Wait()
		a.recMu.Lock()
		errText := a.recErr
		a.recCmd = nil
		a.recStdin = nil
		if a.recDone != nil {
			close(a.recDone)
			a.recDone = nil
		}
		a.recMu.Unlock()
		if _, serr := os.Stat(output); serr == nil {
			a.emitRecEnd(true, "录制已停止并保存："+output)
		} else {
			a.emitRecEnd(false, "录制结束但未生成文件，ffmpeg 报错："+strings.TrimSpace(errText))
		}
	}()
	return "录制已开始", nil
}

// StopScreenRecord 停止屏幕录像：先向 ffmpeg 发送 'q' 优雅退出，
// 若 3 秒仍未退出则强制结束进程。
func (a *App) StopScreenRecord() (string, error) {
	a.recMu.Lock()
	cmd := a.recCmd
	stdin := a.recStdin
	a.recMu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return "", errors.New("当前没有正在进行的录制")
	}
	if stdin != nil {
		_, _ = stdin.Write([]byte("q"))
	}
	// 兜底：3 秒后若仍在运行则强杀，避免界面卡在“录制中”
	go func() {
		time.Sleep(3 * time.Second)
		a.recMu.Lock()
		c := a.recCmd
		a.recMu.Unlock()
		if c != nil && c.Process != nil && c.ProcessState == nil {
			_ = c.Process.Kill()
		}
	}()
	return "正在停止录制…", nil
}
