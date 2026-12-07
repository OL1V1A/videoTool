package main

import (
	"embed"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sync"
)

// 把 ffmpeg / ffprobe 编进主程序，分发时只需单个 exe。
// Windows 无法直接从内存执行 PE 文件，因此首次运行时释放到用户目录。
//
//go:embed runtime/ffmpeg.exe runtime/ffprobe.exe runtime/libwinpthread-1.dll runtime/libz-1.dll
var bundledFS embed.FS

// bundledFiles 按释放顺序排列：exe 与它们依赖的 DLL 必须释放到同一目录。
var bundledFiles = []string{
	"runtime/ffmpeg.exe",
	"runtime/ffprobe.exe",
	"runtime/libwinpthread-1.dll",
	"runtime/libz-1.dll",
}

const (
	bundledFFmpeg  = "runtime/ffmpeg.exe"
	bundledFFprobe = "runtime/ffprobe.exe"
)

var (
	bundledOnce sync.Once
	bundledDir  string
	bundledErr  error
)

// bundledBinDir 返回内置工具的释放目录，优先用户缓存目录，失败回退临时目录。
func bundledBinDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "VideoToolbox", "bin")
	if err := os.MkdirAll(dir, 0755); err == nil {
		return dir, nil
	}
	dir = filepath.Join(os.TempDir(), "VideoToolbox", "bin")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

// extractBundled 把嵌入的 ffmpeg/ffprobe 释放到本地目录。
// 通过内容校验避免每次启动重复写入 200+ MB；已释放且校验通过则直接复用。
func extractBundled() (string, error) {
	bundledOnce.Do(func() {
		dir, err := bundledBinDir()
		if err != nil {
			bundledErr = err
			return
		}
		for _, embedded := range bundledFiles {
			data, err := bundledFS.ReadFile(embedded)
			if err != nil {
				bundledErr = err
				return
			}
			h := fnv.New64a()
			_, _ = h.Write(data)
			sum := fmt.Sprintf("%016x", h.Sum64())

			target := filepath.Join(dir, filepath.Base(embedded))
			marker := target + ".ver"

			// 校验已释放的文件：版本标记一致且大小吻合则跳过写入
			if got, err := os.ReadFile(marker); err == nil && string(got) == sum {
				if st, err := os.Stat(target); err == nil && st.Size() == int64(len(data)) {
					continue
				}
			}

			// 写临时文件再原子替换，避免中途失败留下半截文件
			// exe 需要可执行位；DLL 用普通权限即可
			mode := os.FileMode(0644)
			if filepath.Ext(target) == ".exe" {
				mode = 0755
			}
			tmp := target + ".tmp"
			if err := os.WriteFile(tmp, data, mode); err != nil {
				bundledErr = err
				return
			}
			if err := os.Rename(tmp, target); err != nil {
				// 目标被占用时沿用旧文件（例如录屏进程正在使用）
				if _, statErr := os.Stat(target); statErr == nil {
					_ = os.Remove(tmp)
					continue
				}
				bundledErr = err
				return
			}
			if err := os.WriteFile(marker, []byte(sum), 0644); err != nil {
				bundledErr = err
				return
			}
		}
		bundledDir = dir
	})
	return bundledDir, bundledErr
}
