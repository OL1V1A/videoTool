# 裁剪编译 ffmpeg / ffprobe（Windows · MSYS2）

目标：把 `runtime/ffmpeg.exe` + `runtime/ffprobe.exe` 从 214 MB 压缩到最小，
使最终 `视频工具箱.exe` 从 225 MB 大幅降低，功能与 essentials 版等价。

预计耗时：环境搭好约 30 分钟，首次编译 20–60 分钟（取决于 CPU 和是否编译 x264）。

> ## ✅ 2026-12-07 实战结果（已验证）
>
> 本机已完成编译并集成，实测数据：
>
> | 项目 | 之前 | 现在 |
> |---|---|---|
> | runtime/ffmpeg.exe | 107 MB | **20 MB** |
> | runtime/ffprobe.exe | 107 MB | **20 MB** |
> | 附加 DLL | 无 | libwinpthread-1.dll + libz-1.dll（共 217 KB） |
> | runtime/ 合计 | 214 MB | **39 MB** |
> | 最终 exe | 225 MB | **50 MB** |
>
> 功能已逐项实测：ffprobe 元数据、CPU 转码、GIF（含 paletteuse 两遍法）、PNG 截图、
> MP3 音频转换全部正常；libx264 + h264_nvenc/qsv/amf + hevc 三种 + libvpx-vp9 + gif
> 等 16 个编码器齐全；gdigrab/dshow 输入设备齐全。
>
> **实战踩过的坑（照做可少走弯路）：**
>
> 1. **必须用 `make`（MSYS2 bash 版），不能用 `mingw32-make`。** 后者的 shell 是
>    `cmd.exe`，命令行有 8191 字符上限，编译 329 个对象后归档 `libavcodec.a` 时会报
>    `ar.exe: xxx.objs: No such file or directory`。`pacman -S make` 安装 bash 版。
> 2. **缺包要补**：`pacman -S --noconfirm mingw-w64-x86_64-make mingw-w64-x86_64-ffnvcodec-headers
>    mingw-w64-x86_64-libvpl make`。缺 ffnvcodec → NVENC 编译失败；缺 libvpl → QSV 失败。
> 3. **`--disable-autodetect` 会连带关掉 ffnvcodec 和 pthreads**：必须显式加
>    `--enable-ffnvcodec`；线程改用 `--disable-pthreads --enable-w32threads`（Windows 原生，更省）。
> 4. **png 编码器需要 zlib**：加 `--enable-zlib`，否则截图和 GIF 调色板会失败。
> 5. **configure 组件名用下划线**：`libvpx_vp9` 正确，`libvpx-vp9` 会被忽略；
>    但编译出的编码器显示名是带连字符的 `libvpx-vp9`。
> 6. **gif 编码器要显式加**：`--enable-encoder=...,gif`，否则项目 GIF 功能报
>    `Default encoder for format gif is probably disabled`。
> 7. **静态链接需要手动替换静态库**：MSYS2 的 `.pc` 文件 `Libs.private` 是空的，
>    `--pkg-config-flags=--static` 不生效，链接器优先选 `.dll.a`。实际做法见文末「静态链接补充」。
> 8. 最终仍有 2 个小 DLL（libwinpthread-1.dll、libz-1.dll），已随程序内嵌释放，不影响零依赖分发。

> 当前机器 MSYS2 已安装在 `F:\msys2` 64（源码在 `G:\ffmpeg\ffmpeg`），第 1 步可跳过；
> 历史机器上若未安装，请按下方步骤执行。

> **Windows 用户必读 —— `build.sh` 能在 Windows 上执行吗？**
>
> 能，但**只能在「MSYS2 MINGW64」终端里执行**，不能在普通 PowerShell / CMD 里跑。
> MSYS2 MINGW64 终端自带 bash 和 GNU 工具链（cat / chmod / make / grep），
> 文档里所有命令（含 `cat > build.sh <<'EOF'`、`bash build.sh`）都在这个终端里执行。
>
> 三个常见坑：
> 1. 不要用 Windows 记事本另存 `build.sh`——会存成 CRLF 换行，bash 报 `$'\r': command not found`。
>    文档用 `cat > build.sh <<'EOF'` 在 MSYS2 终端内创建，天然是 LF，无此问题。
> 2. 路径用 MSYS2 风格 `/c/Users/lwj/...`，不要用 `C:\Users\...`（反斜杠在 bash 里是转义符）。
> 3. 不想用脚本文件的话，把第 4 步的 configure 那一整段直接粘贴到 MSYS2 终端逐行执行，效果相同。
>
> 当前机器尚未安装 MSYS2，请先完成第 1 步。

---

## 第 0 步：确认要保留的能力（本项目实际用到的）

| 类别 | 必须保留 |
|---|---|
| 视频编码 | libx264、h264_nvenc/qsv/amf、hevc_nvenc/qsv/amf、libvpx-vp9、copy |
| 音频编码 | aac、libmp3lame、libvorbis、libopus、flac、pcm_s16le |
| 解码 | h264、hevc、mpeg4、vp9、av1、mp3、aac、flac、opus、vorbis、pcm_s16le |
| 滤镜 | scale、fps、transpose、crop、palettegen、paletteuse、concat、apad、setpts、format、**aresample**（音频重采样，ffmpeg 自动插入，必加） |
| 设备 | gdigrab、dshow（录屏） |
| 封装 | mp4/mov、matroska(mkv/webm)、avi、flv、mp3、flac、wav、ogg、gif、adts |
| 协议 | file、pipe（`-progress pipe:1` 读进度，漏掉会导致转码/压缩直接失败）、concat（合并用） |

ffprobe 只需 demuxer + parser，不需要任何编码器/滤镜，所以单独裁剪后只有几 MB。

---

## 第 1 步：安装 MSYS2

1. 下载安装包：https://www.msys2.org/ → `msys2-x86_64-*.exe`
2. 默认安装到 `C:\msys2`（路径不要带中文/空格）
3. 安装后打开 **"MSYS2 MINGW64"** 终端（不是 MSYS，也不是 UCRT64）
4. 执行两次更新（第一次会要求关窗口重开）：

```bash
pacman -Syu
# 关闭窗口，重新打开 MSYS2 MINGW64
pacman -Su
```

---

## 第 2 步：安装编译依赖

在同一个 MINGW64 终端：

```bash
pacman -S --needed \
  mingw-w64-x86_64-toolchain \
  mingw-w64-x86_64-pkgconf \
  mingw-w64-x86_64-nasm \
  mingw-w64-x86_64-diffutils \
  mingw-w64-x86_64-git \
  mingw-w64-x86_64-libx264 \
  mingw-w64-x86_64-libvpx \
  mingw-w64-x86_64-lame \
  mingw-w64-x86_64-libvorbis \
  mingw-w64-x86_64-opus \
  mingw-w64-x86_64-zlib
```

### 硬件编码头文件（三选一或全装）

```bash
# NVIDIA NVENC
pacman -S --needed mingw-w64-x86_64-ffnvcodec-headers

# Intel QSV（oneVPL）
pacman -S --needed mingw-w64-x86_64-libvpl

# AMD AMF
pacman -S --needed mingw-w64-x86_64-amf-headers
```

> 若 `pacman` 提示找不到 `amf-headers`，用 `-Syy` 刷新仓库索引再试。
> 三个都装最省事；缺哪个，前端对应的硬件选项就会消失。

验证头文件就位：

```bash
ls /mingw64/include/ffnvcodec/nvEncodeAPI.h \
    /mingw64/include/vpl/vpl.h \
    /mingw64/include/amf/public/include/core/Context.h
```

---

## 第 3 步：下载 ffmpeg 源码

建议固定版本，便于复现。用 8.0 系列（与当前 essentials 8.1 功能接近）：

```bash
mkdir -p ~/src && cd ~/src
git clone --depth 1 --branch n8.0 https://git.ffmpeg.org/ffmpeg.git ffmpeg
cd ~/src/ffmpeg
```

> 若 `n8.0` 标签不存在，改为 `git ls-remote --tags https://git.ffmpeg.org/ffmpeg.git | tail -20` 查看可用标签。

---

## 第 4 步：configure（核心白名单）

在 `~/src/ffmpeg` 下执行。建议先存成脚本 `build.sh` 再运行，方便微调重跑。

```bash
cat > ~/src/ffmpeg/build.sh <<'EOF'
#!/bin/bash
set -e
make distclean 2>/dev/null || true

./configure \
  --prefix=/mingw64 \
  --target-os=mingw32 \
  --arch=x86_64 \
  --enable-gpl \
  --enable-version3 \
  --enable-static \
  --disable-shared \
  --disable-doc \
  --disable-debug \
  --disable-stripping \
  --disable-network \
  --disable-autodetect \
  --disable-everything \
  --enable-small \
  --enable-pthreads \
  --enable-runtime-cpudetect \
  --enable-swscale \
  --enable-swresample \
  --enable-avfilter \
  --enable-avdevice \
  --enable-libx264 \
  --enable-libvpx \
  --enable-libmp3lame \
  --enable-libvorbis \
  --enable-libopus \
  --enable-nvenc \
  --enable-libvpl \
  --enable-amf \
  \
  --enable-encoder=libx264,h264_nvenc,hevc_nvenc,h264_qsv,hevc_qsv,h264_amf,hevc_amf \
  --enable-encoder=libvpx_vp9,gif,aac,libmp3lame,libvorbis,libopus,flac,pcm_s16le,png \
  --enable-decoder=h264,hevc,mpeg4,vp9,av1,mp3,aac,flac,opus,vorbis,pcm_s16le,png \
  --enable-parser=h264,hevc,mpeg4,vp9,av1,mp3,aac,flac,opus,vorbis,png \
  \
  --enable-filter=scale,fps,transpose,crop,format,setpts,apad,concat \
  --enable-filter=palettegen,paletteuse,null,anull,aresample \
  \
  --enable-protocol=file,pipe \
  --enable-demuxer=mov,matroska,avi,flv,mp3,wav,ogg,flac,concat,image2,rawvideo \
  --enable-muxer=mp4,mov,matroska,avi,flv,mp3,wav,ogg,flac,gif,adts,image2 \
  \
  --enable-indev=gdigrab,dshow \
  --enable-bsf=h264_mp4toannexb,aac_adtstoasc
EOF
chmod +x ~/src/ffmpeg/build.sh
bash ~/src/ffmpeg/build.sh
```

> **注意**：`--enable-encoder=libvpx-vp9` 若报 "unknown component"，改为 `libvpx_vp9`
> （不同版本编码器名不同）；两个都写上通常无害，configure 会忽略不存在的项。

configure 末尾会打印配置摘要。重点确认这几行存在：

```
External libraries: libx264 libvpx libmp3lame libvorbis libopus
Hardware accelerations: nvenc vpl amf
Enabled encoders: ... h264_nvenc h264_qsv h264_amf libx264 ...
```

---

## 第 5 步：编译

```bash
cd ~/src/ffmpeg
make -j$(nproc)
```

内存不足就降并发：`make -j2`。

编译完成后：

```bash
strip ffmpeg.exe ffprobe.exe
ls -lh ffmpeg.exe ffprobe.exe
# 预期：ffmpeg.exe 8–12 MB，ffprobe.exe 3–5 MB
```

---

## 第 6 步：功能自检（关键，别跳过）

```bash
cd ~/src/ffmpeg

echo "=== 编码器 ==="
./ffmpeg.exe -hide_banner -encoders | grep -E "libx264|h264_nvenc|h264_qsv|h264_amf|libvpx-vp9|aac |libmp3lame|libvorbis|libopus|flac|pcm_s16le"

echo "=== 滤镜 ==="
./ffmpeg.exe -hide_banner -filters | grep -E " scale | fps | transpose | crop | palettegen | paletteuse | concat | apad | setpts | format "

echo "=== 设备 ==="
./ffmpeg.exe -hide_banner -devices | grep -E "gdigrab|dshow"

echo "=== demuxer ==="
./ffmpeg.exe -hide_banner -demuxers | grep -E "mov,mp4|matroska|concat| mp3 | wav "
```

任意一项缺失，回到第 4 步在白名单里补上再重编。

---

## 第 7 步：替换到项目并重新构建

```bash
# MSYS2 终端里
cp ~/src/ffmpeg/ffmpeg.exe ~/src/ffmpeg/ffprobe.exe \
   /c/Users/lwj/WorkBuddy/goTool/runtime/

# 切回普通终端（PowerShell 或 Git Bash）
cd C:\Users\lwj\WorkBuddy\goTool
wails build
```

构建后 `build/bin/视频工具箱.exe` 应约 35 MB。

---

## 第 8 步：端到端验证

1. 删除 `%LOCALAPPDATA%\VideoToolbox\bin\` 目录（强制重新释放内置二进制）
2. 启动 exe，确认左下角显示 ffmpeg / ffprobe 就绪
3. 依次跑一遍：视频转码、CPU 压缩、AMF 压缩、截取、GIF、截图、合并、录屏、NCM 转换
4. 若某项报 "Unknown encoder/filter/muxer"，说明白名单漏了，补上重编

---

## 常见坑

| 现象 | 原因 / 解决 |
|---|---|
| `ERROR: libx264 not found` | 没装 `mingw-w64-x86_64-libx264`，或用了 MSYS 终端而非 MINGW64 |
| 硬件选项在软件里消失 | `DetectHardware()` 靠 `ffmpeg -encoders` 判断，缺对应头文件导致编码器没编进去 |
| `Unknown encoder 'libvpx-vp9'` | 该版本编码器名是 `libvpx_vp9`，两个都加到白名单 |
| GIF 转换失败 | 漏了 `gif` muxer 或 `palettegen/paletteuse` 滤镜 |
| 录屏报 `gdigrab not found` | 漏了 `--enable-avdevice --enable-indev=gdigrab,dshow` |
| 合并视频失败 | 漏了 `concat` **filter**（不是 demuxer）或 `apad` |
| 转码/压缩报 `Failed to open progress URL "pipe:1": Protocol not found` | 漏了 `--enable-protocol=pipe`。若已 configure 过，需同时改 `config_components.h`（`CONFIG_PIPE_PROTOCOL 1`）、`ffbuild/config.mak`（`CONFIG_PIPE_PROTOCOL=yes`）和生成的 `libavformat/protocol_list.c`（加入 `&ff_pipe_protocol`），然后强制重编 `file.o`、`protocol_list.o` 并重新链接 |
| 音轨替换/音频转换报 `'aresample' filter not present, cannot convert formats` | 漏了 `--enable-filter=aresample`（音频 s16→fltp 等格式转换时 ffmpeg 自动插入，代码里没显式写所以容易漏）。已 configure 过时改 `config_components.h`（`CONFIG_ARESAMPLE_FILTER 1`）、`ffbuild/config.mak`（`CONFIG_ARESAMPLE_FILTER=yes`）、`libavfilter/filter_list.c`（加 `&ff_af_aresample`），强制重编 `af_aresample.o` + `filter_list.o` 后重链接 |
| NCM 转 aac 失败 | 漏了 `adts` muxer |
| 编译时 `nasm` 报错 | 装 `mingw-w64-x86_64-nasm`，或用 `--disable-x86asm`（体积略增、速度略降） |
| exe 仍依赖 DLL | 检查是否用了 `--disable-shared`，并确认 `ldd ffmpeg.exe` 只有系统 DLL |

---

## 静态链接补充（实战验证）

MSYS2 的 `.pc` 文件 `Libs.private` 是空的，单靠 `--pkg-config-flags=--static` 无法静态链接。
configure 成功后，在链接前对 `ffbuild/config.mak` 做如下替换（用 bash 版 make）：

```bash
cd /g/ffmpeg/ffmpeg
LIB=F:/msys64/mingw64/lib

# 1) 把短库名换成静态库全路径（注意 sed 用 | 作分隔符，避免与路径 / 冲突）
for lib in vpx mp3lame opus vorbis vorbisenc x264 z vpl ogg; do
  sed -i "s|-l${lib} |${LIB}/lib${lib}.a |g" ffbuild/config.mak
done

# 2) mp3lame 静态库依赖 mpg123，且必须放在 mp3lame 之后（链接器从右往左解析）
sed -i "s|${LIB}/libmp3lame.a -lm |${LIB}/libmp3lame.a ${LIB}/libmpg123.a -lm |" ffbuild/config.mak

# 3) libvpl 是 C++ 库，需要 libstdc++，同样放在 libvpl 之后
sed -i "s|^EXTRALIBS-avutil=|EXTRALIBS-avutil=|" ffbuild/config.mak
sed -i "s|^EXTRALIBS-avutil=\(.*\)$|EXTRALIBS-avutil=\1 ${LIB}/libstdc++.a|" ffbuild/config.mak

# 4) shlwapi 提供 PathIsRelativeW 等（mpg123 需要），放 avcodec 末尾
sed -i "s|^EXTRALIBS-avcodec=\(.*\)$|EXTRALIBS-avcodec=\1 -lshlwapi|" ffbuild/config.mak

# 5) 重新链接（对象文件无需重编）
rm -f ffmpeg.exe ffprobe.exe ffmpeg_g.exe ffprobe_g.exe
make -j4

# 6) 检查第三方 DLL 依赖
objdump -p ffmpeg.exe | grep "DLL Name" | grep -viE "KERNEL32|USER32|GDI32|msvcrt|ole32|OLEAUT32|SHELL32|SHLWAPI|bcrypt"
```

替换后仍会剩 `libwinpthread-1.dll` 和 `libz-1.dll`（约 217 KB）。这两个 DLL 已随程序
内嵌释放到 ffmpeg 同目录，分发时无需额外处理。想彻底消除可继续研究 GCC 运行时的
静态链接，但收益有限、复杂度高，不建议。

---

## 授权提醒

带 libx264 的 ffmpeg 是 **GPL** 构建。随软件分发时：
- 通过 exec 调用通常视为独立程序，Go 主程序不必开源
- 但需随包附上 GPL 许可证文本及 ffmpeg 源码获取方式
- 若介意，可去掉 `--enable-gpl --enable-libx264` 改用其他 H.264 编码器，画质会下降
