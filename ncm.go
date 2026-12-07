package main

// 音乐格式转换：解析网易云 NCM 容器（AES 解密密钥 + 变体 RC4 流解密音频），
// 再交给 ffmpeg 转成 MP3 / FLAC / M4A / OGG / WAV / AAC / Opus。
// 也支持直接输入普通音频文件做格式互转。

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	// NCM 容器内两层 AES-ECB 的固定密钥（公开格式规范）
	ncmCoreKey, _ = hex.DecodeString("687A4852416D736F356B496E62617857")
	ncmMetaKey, _ = hex.DecodeString("2331346C6A6B5F215C5D2630553C2728")
)

var errNotNCM = errors.New("不是有效的 NCM 文件")

// NcmInfo 展示给前端的 NCM 元信息
type NcmInfo struct {
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Album    string  `json:"album"`
	Format   string  `json:"format"`   // 容器内原始音频格式，如 mp3 / flac
	Duration float64 `json:"duration"` // 秒
}

// ncmMeta 容器内的 JSON 元数据
type ncmMeta struct {
	MusicName string     `json:"musicName"`
	Artist    [][]string `json:"artist"`
	Album     string     `json:"album"`
	Format    string     `json:"format"`
	Duration  float64    `json:"duration"` // 毫秒
}

type ncmData struct {
	meta  ncmMeta
	audio []byte
}

// MusicOpts 音乐转换选项
type MusicOpts struct {
	Format     string `json:"format"`     // mp3/flac/m4a/ogg/wav/aac/opus/original
	Bitrate    int    `json:"bitrate"`    // kbps，0=按格式取默认高音质
	SampleRate int    `json:"sampleRate"` // Hz，0=保持
	Channels   int    `json:"channels"`   // 0=保持，1=单声道，2=立体声
}

// SelectMusicFile 选择 NCM 或常见音频文件
func (a *App) SelectMusicFile() string {
	result, _ := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择音乐文件（NCM / 常见音频）",
		Filters: []runtime.FileFilter{
			{DisplayName: "网易云 NCM 音乐 (*.ncm)", Pattern: "*.ncm"},
			{DisplayName: "常见音频 (*.mp3;*.flac;*.m4a;*.aac;*.wav;*.ogg;*.opus)", Pattern: "*.mp3;*.flac;*.m4a;*.aac;*.wav;*.ogg;*.opus"},
			{DisplayName: "所有文件 (*.*)", Pattern: "*.*"},
		},
	})
	return result
}

// SelectDirectory 选择目录（批量转换的源目录 / 输出目录）
func (a *App) SelectDirectory() string {
	result, _ := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择目录",
	})
	return result
}

// BatchConvertMusic 批量转换目录下的所有 NCM 文件。
// 输出文件名与源文件一致，仅扩展名按目标格式替换；单个失败不影响其余文件。
func (a *App) BatchConvertMusic(inputDir, outputDir string, o MusicOpts) (string, error) {
	if inputDir == "" || outputDir == "" {
		return "", errors.New("请选择源目录和输出目录")
	}
	entries, err := os.ReadDir(inputDir)
	if err != nil {
		return "", fmt.Errorf("读取源目录失败：%v", err)
	}
	files := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".ncm") {
			continue
		}
		files = append(files, filepath.Join(inputDir, entry.Name()))
	}
	if len(files) == 0 {
		return "", errors.New("源目录中没有找到 .ncm 文件")
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return "", fmt.Errorf("创建输出目录失败：%v", err)
	}

	format := strings.ToLower(strings.TrimSpace(o.Format))
	if format == "" {
		format = "mp3"
	}
	targetExt := ""
	if format != "original" && format != "source" {
		_, _, targetExt = audioCodecFor(format)
		if targetExt == "" {
			return "", fmt.Errorf("不支持的目标格式：%s", o.Format)
		}
	}

	a.batchTotal = len(files)
	a.batchDone = 0
	defer func() { a.batchTotal, a.batchDone = 0, 0 }()

	okCount, failCount := 0, 0
	for i, f := range files {
		ext := targetExt
		if ext == "" {
			// 「仅解密导出」按各文件容器内的原始格式决定后缀
			ext = "mp3"
			if d, e := readNCM(f, false); e == nil && d.meta.Format != "" {
				ext = strings.ToLower(d.meta.Format)
			}
		}
		base := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		out := filepath.Join(outputDir, base+"."+ext)
		a.emit("batchlog", map[string]string{
			"text": fmt.Sprintf("[%d/%d] %s → %s", i+1, len(files), filepath.Base(f), filepath.Base(out)),
			"type": "",
		})
		if _, e := a.ConvertMusic(f, out, o); e != nil {
			failCount++
			a.emit("batchlog", map[string]string{
				"text": "✘ " + filepath.Base(f) + " 失败：" + e.Error(),
				"type": "err",
			})
		} else {
			okCount++
			a.batchDone++
			a.emitProgress(100)
		}
	}
	a.emitProgress(100)
	return fmt.Sprintf("成功 %d 个，失败 %d 个，共 %d 个 NCM 文件", okCount, failCount, len(files)), nil
}

// GetNcmInfo 读取 NCM 元信息。非 NCM 文件返回 (nil, nil)，由前端回退到普通音频处理。
func (a *App) GetNcmInfo(path string) (*NcmInfo, error) {
	d, err := readNCM(path, false)
	if errors.Is(err, errNotNCM) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	artists := make([]string, 0, len(d.meta.Artist))
	for _, ar := range d.meta.Artist {
		if len(ar) > 0 && ar[0] != "" {
			artists = append(artists, ar[0])
		}
	}
	return &NcmInfo{
		Title:    d.meta.MusicName,
		Artist:   strings.Join(artists, " / "),
		Album:    d.meta.Album,
		Format:   strings.ToLower(d.meta.Format),
		Duration: d.meta.Duration / 1000,
	}, nil
}

// ConvertMusic 把 NCM（或普通音频）转换成指定格式。format=original 时仅解密导出原始音频。
func (a *App) ConvertMusic(input, output string, o MusicOpts) (string, error) {
	if input == "" || output == "" {
		return "", errors.New("请选择输入文件和输出路径")
	}
	if _, err := os.Stat(input); err != nil {
		return "", fmt.Errorf("输入文件不存在：%v", err)
	}

	src := input
	var total float64
	cleanup := func() {}

	d, err := readNCM(input, true)
	if err == nil {
		// NCM：解密到临时文件，原始格式来自元数据，缺失时按魔数嗅探
		rawFormat := strings.ToLower(d.meta.Format)
		if rawFormat != "mp3" && rawFormat != "flac" && rawFormat != "m4a" &&
			rawFormat != "aac" && rawFormat != "ogg" && rawFormat != "wav" && rawFormat != "opus" {
			rawFormat = detectAudioExt(d.audio)
		}
		tmpDir, e := os.MkdirTemp("", "ncm-convert-")
		if e != nil {
			return "", fmt.Errorf("创建临时目录失败：%v", e)
		}
		cleanup = func() { _ = os.RemoveAll(tmpDir) }
		src = filepath.Join(tmpDir, "decrypted."+rawFormat)
		if e := os.WriteFile(src, d.audio, 0600); e != nil {
			cleanup()
			return "", fmt.Errorf("写入临时音频失败：%v", e)
		}
		total = d.meta.Duration / 1000
		if d.meta.MusicName != "" {
			a.emit("notice", "已解析 NCM：「"+d.meta.MusicName+"」，原始格式 "+strings.ToUpper(rawFormat))
		}
	} else if !errors.Is(err, errNotNCM) {
		return "", err
	} else {
		// 扩展名是 .ncm 却解析失败时，明确提示，避免把加密文件直接交给 ffmpeg
		if strings.EqualFold(filepath.Ext(input), ".ncm") {
			return "", fmt.Errorf("NCM 文件解析失败：文件头不是有效的网易云加密格式，可能是不受支持的版本")
		}
		// 普通音频：直接读取时长即可
		if info, e := a.GetAudioInfo(input); e == nil && info != nil {
			total = info.Duration
		}
	}
	defer cleanup()

	format := strings.ToLower(strings.TrimSpace(o.Format))
	if format == "" {
		format = "mp3"
	}

	// 仅解密导出：不做重编码，字节级还原
	if format == "original" || format == "source" {
		if e := ensureOutputDir(output); e != nil {
			return "", e
		}
		if e := copyFile(src, output); e != nil {
			return "", fmt.Errorf("导出原始音频失败：%v", e)
		}
		a.emitProgress(100)
		return output, nil
	}

	codec, defaultBitrate, ext := audioCodecFor(format)
	if codec == "" {
		return "", fmt.Errorf("不支持的目标格式：%s", o.Format)
	}
	if filepath.Ext(output) == "" {
		output += "." + ext
	}
	if e := ensureOutputDir(output); e != nil {
		return "", e
	}

	args := []string{"-y", "-i", src, "-map", "0:a:0", "-vn", "-c:a", codec}
	switch format {
	case "flac":
		args = append(args, "-compression_level", "6")
	case "wav":
		// PCM 无码率参数
	case "aac":
		args = append(args, "-f", "adts")
	case "m4a":
		args = append(args, "-movflags", "+faststart")
	}
	if defaultBitrate > 0 {
		br := o.Bitrate
		if br <= 0 {
			br = defaultBitrate
		}
		args = append(args, "-b:a", strconv.Itoa(br)+"k")
	}
	if o.SampleRate > 0 {
		args = append(args, "-ar", strconv.Itoa(o.SampleRate))
	}
	if o.Channels == 1 || o.Channels == 2 {
		args = append(args, "-ac", strconv.Itoa(o.Channels))
	}
	args = append(args, output)

	if _, err := a.runFFmpeg(args, total); err != nil {
		return "", err
	}
	return output, nil
}

// audioCodecFor 返回目标格式对应的编码器、默认码率(kbps)与扩展名。默认码率为 0 表示无损/不设置。
func audioCodecFor(format string) (string, int, string) {
	switch strings.ToLower(format) {
	case "mp3":
		return "libmp3lame", 320, "mp3"
	case "m4a":
		return "aac", 256, "m4a"
	case "aac":
		return "aac", 256, "aac"
	case "ogg":
		return "libvorbis", 160, "ogg"
	case "opus":
		return "libopus", 128, "opus"
	case "flac":
		return "flac", 0, "flac"
	case "wav":
		return "pcm_s16le", 0, "wav"
	}
	return "", 0, ""
}

// ---------------- NCM 容器解析 ----------------

// readNCM 解析 NCM；withAudio=false 时只读头与元数据。
func readNCM(path string, withAudio bool) (*ncmData, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开文件失败：%v", err)
	}
	defer f.Close()

	read := func(n int, what string) []byte {
		b := make([]byte, n)
		if _, e := io.ReadFull(f, b); e != nil {
			err = fmt.Errorf("读取%s失败：%v", what, e)
		}
		return b
	}

	header := read(14, "文件头")
	if err != nil {
		return nil, err
	}
	// 部分网易云客户端导出的文件头是大写 CTENFDAM，需兼容大小写
	if !bytes.EqualFold(header[:8], []byte("ctenfdam")) {
		return nil, errNotNCM
	}
	keyLen := int(binary.LittleEndian.Uint32(header[10:14]))
	if keyLen <= 0 || keyLen > 4096 {
		return nil, fmt.Errorf("NCM 密钥长度异常：%d", keyLen)
	}

	keyCipher := read(keyLen, "音频密钥")
	if err != nil {
		return nil, err
	}
	xorInPlace(keyCipher, 0x64)
	keyPlain, e := aesECBDecrypt(keyCipher, ncmCoreKey)
	if e != nil {
		return nil, fmt.Errorf("解密音频密钥失败：%v", e)
	}
	keyPlain, e = pkcs7Unpad(keyPlain)
	if e != nil {
		return nil, fmt.Errorf("音频密钥填充无效：%v", e)
	}
	if !bytes.HasPrefix(keyPlain, []byte("neteasecloudmusic")) {
		return nil, errors.New("音频密钥格式不正确")
	}
	audioKey := append([]byte(nil), keyPlain[17:]...)
	if len(audioKey) == 0 {
		return nil, errors.New("音频密钥为空")
	}

	metaLenBytes := read(4, "元数据长度")
	if err != nil {
		return nil, err
	}
	metaLen := int(binary.LittleEndian.Uint32(metaLenBytes))
	if metaLen <= 0 || metaLen > 64*1024*1024 {
		return nil, fmt.Errorf("NCM 元数据长度异常：%d", metaLen)
	}
	metaEnc := read(metaLen, "元数据")
	if err != nil {
		return nil, err
	}
	xorInPlace(metaEnc, 0x63)
	const metaPrefix = "163 key(Don't modify):"
	if !bytes.HasPrefix(metaEnc, []byte(metaPrefix)) {
		return nil, errors.New("元数据格式不正确")
	}
	metaCipher, e := base64.StdEncoding.DecodeString(string(metaEnc[len(metaPrefix):]))
	if e != nil {
		return nil, fmt.Errorf("元数据 Base64 解码失败：%v", e)
	}
	metaPlain, e := aesECBDecrypt(metaCipher, ncmMetaKey)
	if e != nil {
		return nil, fmt.Errorf("解密元数据失败：%v", e)
	}
	metaPlain, e = pkcs7Unpad(metaPlain)
	if e != nil {
		return nil, fmt.Errorf("元数据填充无效：%v", e)
	}
	if bytes.HasPrefix(metaPlain, []byte("music:")) {
		metaPlain = metaPlain[6:]
	}
	var meta ncmMeta
	if e := json.Unmarshal(metaPlain, &meta); e != nil {
		return nil, fmt.Errorf("解析元数据 JSON 失败：%v", e)
	}

	result := &ncmData{meta: meta}
	if !withAudio {
		return result, nil
	}

	// 封面 CRC(4) + 未知(5) + 封面长度(4) + 封面数据
	_ = read(9, "封面信息")
	if err != nil {
		return nil, err
	}
	imgLenBytes := read(4, "封面长度")
	if err != nil {
		return nil, err
	}
	imgLen := int64(binary.LittleEndian.Uint32(imgLenBytes))
	if imgLen < 0 || imgLen > 1<<31 {
		return nil, fmt.Errorf("封面长度异常：%d", imgLen)
	}
	if _, e := io.CopyN(io.Discard, f, imgLen); e != nil {
		return nil, fmt.Errorf("跳过封面失败：%v", e)
	}

	encrypted, e := io.ReadAll(f)
	if e != nil {
		return nil, fmt.Errorf("读取音频数据失败：%v", e)
	}
	result.audio = decryptNcmAudio(encrypted, buildNcmSBox(audioKey))
	return result, nil
}

func xorInPlace(b []byte, k byte) {
	for i := range b {
		b[i] ^= k
	}
}

// aesECBDecrypt 用标准库实现 AES-128-ECB 解密（Go 标准库不直接提供 ECB 模式）
func aesECBDecrypt(data, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("密文长度 %d 不是 %d 的倍数", len(data), aes.BlockSize)
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Decrypt(out[i:i+aes.BlockSize], data[i:i+aes.BlockSize])
	}
	return out, nil
}

func pkcs7Unpad(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("空数据")
	}
	n := int(b[len(b)-1])
	if n <= 0 || n > aes.BlockSize || n > len(b) {
		return nil, fmt.Errorf("填充字节 %d 无效", n)
	}
	for _, v := range b[len(b)-n:] {
		if int(v) != n {
			return nil, errors.New("填充内容不一致")
		}
	}
	return b[:len(b)-n], nil
}

// buildNcmSBox 按 NCM 变体 RC4-KSA 由音频密钥生成 S 盒
func buildNcmSBox(key []byte) [256]byte {
	var box [256]byte
	for i := range box {
		box[i] = byte(i)
	}
	var c, last byte
	offset := 0
	for i := 0; i < 256; i++ {
		swap := box[i]
		c = byte((int(swap) + int(last) + int(key[offset])) & 0xff)
		offset++
		if offset >= len(key) {
			offset = 0
		}
		box[i] = box[c]
		box[c] = swap
		last = c
	}
	return box
}

// decryptNcmAudio 按 0x8000 分块解密，每块内 i 从 1 开始重新计数
func decryptNcmAudio(src []byte, box [256]byte) []byte {
	out := make([]byte, len(src))
	for off := 0; off < len(src); off += 0x8000 {
		end := off + 0x8000
		if end > len(src) {
			end = len(src)
		}
		for i := 1; i <= end-off; i++ {
			j := byte(i & 0xff)
			a := box[j]
			b := box[(int(a)+int(j))&0xff]
			ks := box[(int(a)+int(b))&0xff]
			out[off+i-1] = src[off+i-1] ^ ks
		}
	}
	return out
}

// detectAudioExt 按魔数判断解密后的原始音频格式
func detectAudioExt(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("fLaC")):
		return "flac"
	case bytes.HasPrefix(b, []byte("ID3")):
		return "mp3"
	case len(b) > 1 && b[0] == 0xff && (b[1]&0xe0) == 0xe0:
		return "mp3"
	case bytes.HasPrefix(b, []byte("OggS")):
		return "ogg"
	case len(b) > 8 && string(b[4:8]) == "ftyp":
		return "m4a"
	case bytes.HasPrefix(b, []byte("RIFF")):
		return "wav"
	default:
		return "mp3"
	}
}

func ensureOutputDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}
	return os.MkdirAll(dir, 0755)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
