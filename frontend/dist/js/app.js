// 注意：本文件以「经典脚本」方式加载（非 ES module），直接调用 Wails 注入的全局对象，
// 避免 WebView2 因 MIME 类型问题拒绝执行 module 脚本导致整个前端不运行。
const Status = () => window.go.main.App.Status();
const DetectHardware = () => window.go.main.App.DetectHardware();
const SelectInputFile = () => window.go.main.App.SelectInputFile();
const SelectAudioFile = () => window.go.main.App.SelectAudioFile();
const SelectMusicFile = () => window.go.main.App.SelectMusicFile();
const SelectDirectory = () => window.go.main.App.SelectDirectory();
const GetNcmInfo = (p) => window.go.main.App.GetNcmInfo(p);
const ConvertMusic = (i, o, x) => window.go.main.App.ConvertMusic(i, o, x);
const BatchConvertMusic = (s, o, x) => window.go.main.App.BatchConvertMusic(s, o, x);
const SelectOutputFile = (d) => window.go.main.App.SelectOutputFile(d);
const ShowInfo = (t, m) => window.go.main.App.ShowInfo(t, m);
const GetVideoInfo = (p) => window.go.main.App.GetVideoInfo(p);
const GetAudioInfo = (p) => window.go.main.App.GetAudioInfo(p);
const ExtractFrame = (...a) => window.go.main.App.ExtractFrame(...a);
const ReplaceAudio = (...a) => window.go.main.App.ReplaceAudio(...a);
const TranscodeEx = (i, o, x) => window.go.main.App.TranscodeEx(i, o, x);
const CompressEx = (i, o, x) => window.go.main.App.CompressEx(i, o, x);
const TrimEx = (i, o, x) => window.go.main.App.TrimEx(i, o, x);
const VideoToGif = (i, o, x) => window.go.main.App.VideoToGif(i, o, x);
const ExtractFrames = (i, p, iv, c, w) => window.go.main.App.ExtractFrames(i, p, iv, c, w);
const MergeVideos = (inputs, o, x) => window.go.main.App.MergeVideos(inputs, o, x);
const ListAudioDevices = () => window.go.main.App.ListAudioDevices();
const ListWindows = () => window.go.main.App.ListWindows();
const StartScreenRecord = (o, x) => window.go.main.App.StartScreenRecord(o, x);
const StopScreenRecord = () => window.go.main.App.StopScreenRecord();
const EventsOn = (n, cb) => window.runtime.EventsOn(n, cb);

// ---------- 全局状态 ----------
const state = {
  info: "", tc: "", cp: "", tr: "", sh: "", au: "", auAudio: "", mu: "",
};
let mergeFiles = []; // 合并文件列表
let musicSrcFormat = "mp3"; // 音乐模块：源音频格式（用于"仅解密导出"的默认后缀）

const VIEW_META = {
  info: { title: "视频信息", desc: "查看视频的编码、分辨率、时长等基本信息" },
  transcode: { title: "格式转码", desc: "将视频转换为不同的封装格式与编码器，支持码率/帧率/旋转/裁剪" },
  compress: { title: "视频压缩", desc: "降低码率以减小文件体积，画质可控" },
  trim: { title: "片段截取", desc: "截取视频片段，支持重新编码与裁剪" },
  shot: { title: "截图 / GIF", desc: "单张截图、批量截图、视频转 GIF" },
  merge: { title: "视频合并", desc: "将多个视频按顺序拼接为一个" },
  audio: { title: "音轨替换", desc: "用新的音频替换原音轨，或移除音轨" },
  music: { title: "音乐转换", desc: "解析网易云 NCM 音乐并转换为 MP3 / FLAC / M4A 等播放格式" },
  record: { title: "屏幕录像", desc: "录制屏幕为视频（支持区域/音频/硬件编码）" },
};

// ---------- 工具函数 ----------
function $(id) { return document.getElementById(id); }

function log(msg, type = "") {
  const el = $("log");
  const line = document.createElement("div");
  if (type) line.className = "line-" + type;
  const t = new Date().toLocaleTimeString("zh-CN", { hour12: false });
  line.textContent = `[${t}] ${msg}`;
  el.appendChild(line);
  el.scrollTop = el.scrollHeight;
}

function setProgress(pct) {
  const fill = $("progFill");
  const text = $("progText");
  fill.classList.remove("indeterminate");
  if (pct < 0) {
    fill.classList.add("indeterminate");
    text.textContent = "处理中…";
  } else {
    fill.style.width = pct.toFixed(1) + "%";
    text.textContent = pct >= 100 ? "完成 100%" : `处理中 ${pct.toFixed(0)}%`;
  }
}

function defaultOut(input, suffix, ext) {
  if (!input) return "";
  const dot = input.lastIndexOf(".");
  const base = dot >= 0 ? input.slice(0, dot) : input;
  return base + suffix + (ext || "");
}

function fmtSize(bytes) {
  if (!bytes) return "-";
  const u = ["B", "KB", "MB", "GB"];
  let i = 0, n = bytes;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return n.toFixed(1) + " " + u[i];
}
function fmtDuration(s) {
  if (!s) return "-";
  const m = Math.floor(s / 60);
  const sec = (s % 60).toFixed(1);
  return `${m}分${sec}秒`;
}
function fmtClock(sec) {
  sec = Math.max(0, Math.floor(sec));
  const m = Math.floor(sec / 60).toString().padStart(2, "0");
  const s = (sec % 60).toString().padStart(2, "0");
  return `${m}:${s}`;
}

// ---------- 硬件加速（GPU）----------
let HW = { encoders: [], gpus: [] };

function populateHardwareUI() {
  const ids = ["tc-hw", "cp-hw", "tr-hw", "mg-hw"];
  const encs = HW.encoders || [];
  ids.forEach((id) => {
    const sel = $(id);
    if (!sel) return;
    sel.innerHTML = '<option value="off">关闭（CPU 软件编码）</option>';
    encs.forEach((e) => {
      const opt = document.createElement("option");
      opt.value = e.value;
      opt.textContent = e.label + (e.available === "true" ? "" : "（未检测到对应 GPU）");
      if (e.available !== "true") opt.disabled = true;
      sel.appendChild(opt);
    });
  });
  const gpuEl = $("gpuStatus");
  if (HW.gpus && HW.gpus.length) {
    gpuEl.textContent = "GPU：" + HW.gpus.join(" / ");
  } else {
    gpuEl.textContent = "未识别到 GPU（仍可手动尝试硬件编码）";
  }
}

$("tc-hw").addEventListener("change", (e) => {
  $("tc-vcodec").disabled = e.target.value !== "off";
});

// ---------- 编码设置联动 ----------
// CPU 软件编码时才需要线程数；GPU 编码时才需要质量模式 / 目标码率。
// 仅 VBR 模式启用目标码率输入框。
const ENCODE_MODULES = ["tc", "cp", "tr", "mg"];

function syncEncodeFields(prefix) {
  const hw = $(prefix + "-hw");
  const threads = $(prefix + "-threads");
  const mode = $(prefix + "-hwmode");
  const bitrate = $(prefix + "-hwbr");
  if (!hw || !threads) return;
  const cpu = hw.value === "off" || hw.value === "";
  threads.disabled = !cpu;
  if (mode) mode.disabled = cpu;
  if (bitrate) bitrate.disabled = cpu || (mode && mode.value !== "vbr");
  if (prefix === "tc") {
    // 恒定质量模式不使用目标码率；CPU / VBR 模式下才生效
    $("tc-vbr").disabled = !cpu && mode && mode.value !== "vbr";
  }
}

ENCODE_MODULES.forEach((p) => {
  const hw = $(p + "-hw");
  const mode = $(p + "-hwmode");
  if (hw) hw.addEventListener("change", () => syncEncodeFields(p));
  if (mode) mode.addEventListener("change", () => syncEncodeFields(p));
  syncEncodeFields(p);
});

// 录屏：选 libx264 时才启用线程数
function syncRecordThreads() {
  $("rc-threads").disabled = $("rc-vcodec").value !== "libx264";
}
$("rc-vcodec").addEventListener("change", syncRecordThreads);
syncRecordThreads();

// ---------- 视图切换 ----------
function switchView(name) {
  document.querySelectorAll(".nav-item").forEach((b) =>
    b.classList.toggle("active", b.dataset.view === name)
  );
  document.querySelectorAll(".view").forEach((v) =>
    v.classList.toggle("hidden", v.id !== "view-" + name)
  );
  $("viewTitle").textContent = VIEW_META[name].title;
  $("viewDesc").textContent = VIEW_META[name].desc;
}

// ---------- 视频信息展示 ----------
async function loadInfoInto(boxId, path) {
  const box = $(boxId);
  if (!path) { box.classList.add("hidden"); box.innerHTML = ""; return; }
  const info = await GetVideoInfo(path);
  if (!info) { box.classList.add("hidden"); return; }
  const items = [
    ["格式", info.format || "-"],
    ["时长", fmtDuration(info.duration)],
    ["分辨率", info.width && info.height ? `${info.width}×${info.height}` : "-"],
    ["视频编码", info.videoCodec || "-"],
    ["音频编码", info.audioCodec || "-"],
    ["文件大小", fmtSize(info.sizeBytes)],
  ];
  box.innerHTML = items
    .map(([k, v]) => `<div class="info-item"><div class="k">${k}</div><div class="v">${v}</div></div>`)
    .join("");
  box.classList.remove("hidden");
}

async function loadMiniInfo(boxId, path) {
  const box = $(boxId);
  if (!path) { box.textContent = ""; return; }
  try {
    const info = await GetVideoInfo(path);
    box.textContent = `时长 ${fmtDuration(info.duration)} ｜ 分辨率 ${info.width}×${info.height} ｜ 视频 ${info.videoCodec} ｜ 音频 ${info.audioCodec}`;
  } catch (e) {
    box.textContent = "无法读取信息：" + e;
  }
}

// 音乐模块：NCM 显示容器内元信息；普通音频显示时长
async function loadMusicInfo(path) {
  const box = $("mu-info");
  box.textContent = "正在读取音乐信息…";
  try {
    const ncm = await GetNcmInfo(path);
    if (ncm) {
      musicSrcFormat = ncm.format || "mp3";
      const parts = ["NCM · 原始格式 " + (ncm.format || "未知").toUpperCase()];
      if (ncm.title) parts.push(ncm.title);
      if (ncm.artist) parts.push(ncm.artist);
      if (ncm.album) parts.push(ncm.album);
      if (ncm.duration > 0) parts.push("时长 " + fmtDuration(ncm.duration));
      box.textContent = parts.join(" ｜ ");
      return;
    }
  } catch (e) {
    // 非 NCM 或元信息损坏，按普通音频处理
  }
  try {
    const info = await GetAudioInfo(path);
    const ext = (path.split(".").pop() || "mp3").toLowerCase();
    musicSrcFormat = ext === "ncm" ? "mp3" : ext;
    box.textContent = "普通音频 ｜ 时长 " + fmtDuration(info.duration);
  } catch (e) {
    box.textContent = "无法读取音乐信息：" + e;
  }
}

// ---------- 文件选择绑定 ----------
const SELECT_MAP = {
  info: { input: "info-input", state: "info", mini: "infoResult", full: true },
  tc: { input: "tc-input", state: "tc", mini: "tc-info" },
  cp: { input: "cp-input", state: "cp", mini: "cp-info" },
  tr: { input: "tr-input", state: "tr", mini: "tr-info" },
  sh: { input: "sh-input", state: "sh", mini: "sh-info" },
  au: { input: "au-input", state: "au", mini: "au-info" },
  mu: { input: "mu-input", state: "mu", mini: "mu-info", music: true },
};

document.querySelectorAll("[data-select]").forEach((btn) => {
  btn.addEventListener("click", async () => {
    const cfg = SELECT_MAP[btn.dataset.select];
    const path = cfg.music ? await SelectMusicFile() : await SelectInputFile();
    if (!path) return;
    $(cfg.input).value = path;
    state[cfg.state] = path;
    if (cfg.music) {
      await loadMusicInfo(path);
    } else if (cfg.full) {
      await loadInfoInto(cfg.mini, path);
    } else {
      await loadMiniInfo(cfg.mini, path);
    }
    // 压缩模块：按视频时长初始化视频片段条（默认全段）
    if (cfg.state === "cp") {
      try {
        const info = await GetVideoInfo(path);
        videoBar.setDuration(info && info.duration > 0 ? info.duration : 0);
      } catch (e) {
        videoBar.reset();
      }
    }
  });
});

// ---------- 输出位置选择 ----------
const OUT_MAP = {
  tc: { input: "tc-input", out: "tc-output", suffix: "_transcoded", ext: ".mp4", fmtId: "tc-fmt" },
  cp: { input: "cp-input", out: "cp-output", suffix: "_compressed", ext: ".mp4", fmtId: "cp-fmt" },
  tr: { input: "tr-input", out: "tr-output", suffix: "_clip", ext: ".mp4" },
  au: { input: "au-input", out: "au-output", suffix: "_audio", ext: ".mp4", fmtId: "au-fmt" },
  mu: { input: "mu-input", out: "mu-output", suffix: "_converted", ext: ".mp3", fmtId: "mu-fmt" },
  fr: { input: "sh-input", out: "fr-output", suffix: "_frame", ext: ".png" },
  gif: { input: "sh-input", out: "gif-output", suffix: "_gif", ext: ".gif" },
  mg: { input: null, out: "mg-output", suffix: "_merged", ext: ".mp4", fmtId: "mg-fmt", listKey: "mergeFiles" },
  rc: { input: null, out: "rc-output", suffix: "", ext: ".mp4", fixedName: "屏幕录制.mp4" },
};

document.querySelectorAll("[data-output]").forEach((btn) => {
  btn.addEventListener("click", async () => {
    const cfg = OUT_MAP[btn.dataset.output];
    let input = "";
    if (cfg.input) input = state[cfg.input.replace("-input", "")] || $(cfg.input).value;
    let def;
    if (cfg.fixedName) {
      def = cfg.fixedName;
    } else if (cfg.listKey) {
      const arr = mergeFiles;
      def = arr.length ? defaultOut(arr[0], cfg.suffix, "." + $(cfg.fmtId).value) : "";
    } else {
      def = defaultOut(input, cfg.suffix, cfg.ext);
      if (cfg.fmtId) {
        let f = $(cfg.fmtId).value;
        if (f === "original") f = musicSrcFormat || "mp3"; // 仅解密导出时用源格式后缀
        def = defaultOut(input, cfg.suffix, "." + f);
      }
    }
    const path = await SelectOutputFile(def.split(/[\\/]/).pop());
    if (path) $(cfg.out).value = path;
  });
});

$("au-select-audio").addEventListener("click", async () => {
  const path = await SelectAudioFile();
  if (path) { $("au-audio").value = path; state.auAudio = path; }
});

// ---------- 压缩模块：通用「片段选择条」（视频截取 / 音轨替换共用） ----------
function arClamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }
function arRound(v) { return Math.round(v * 10) / 10; } // 精确到 0.1 秒

// 创建一个可拖动选择 [start, end] 的进度条。
// ids: { bar, track, selection, hStart, hEnd, bubStart, bubEnd, foot }
function createSegBar(ids) {
  const st = {
    dur: 0,       // 媒体总时长（秒）
    start: 0,     // 选中起点（秒）
    end: 0,       // 选中终点（秒），0 = 到结尾
    dragging: "", // "" / "start" / "end"
  };
  const $ = (id) => document.getElementById(id);
  const posPct = (sec) => st.dur ? arClamp(sec / st.dur, 0, 1) * 100 : 0;
  const effEnd = () => st.end > 0 ? Math.min(st.end, st.dur) : st.dur;

  function render() {
    const e = effEnd();
    const sPos = posPct(st.start);
    const ePos = posPct(e);
    $(ids.hStart).style.left = sPos + "%";
    $(ids.hEnd).style.left = ePos + "%";
    $(ids.selection).style.left = sPos + "%";
    $(ids.selection).style.width = Math.max(0, ePos - sPos) + "%";
    // 气泡显示在两端圆点上方，标注各自的秒数
    $(ids.bubStart).style.left = sPos + "%";
    $(ids.bubEnd).style.left = ePos + "%";
    $(ids.bubStart).textContent = arRound(st.start).toFixed(1) + "s";
    $(ids.bubEnd).textContent = arRound(e).toFixed(1) + "s";
    // 下方显示选中时长
    $(ids.foot).innerHTML = "已选 <b>" + arRound(e - st.start).toFixed(1) + "</b> 秒 ｜ 全长 " + arRound(st.dur).toFixed(1) + " 秒";
  }

  function setDuration(dur) {
    st.dur = dur > 0 ? dur : 0;
    st.start = 0;
    st.end = 0; // 默认全段
    $(ids.bar).classList.toggle("active", st.dur > 0);
    render();
  }

  function reset() {
    st.dur = 0; st.start = 0; st.end = 0; st.dragging = "";
    $(ids.bar).classList.remove("active");
  }

  function applyDrag(clientX) {
    const rect = $(ids.track).getBoundingClientRect();
    if (!rect.width || !st.dur) return;
    const t = arRound(arClamp((clientX - rect.left) / rect.width, 0, 1) * st.dur);
    if (st.dragging === "start") {
      const max = arRound(effEnd() - 0.1);
      st.start = arRound(arClamp(t, 0, Math.max(0, max)));
    } else if (st.dragging === "end") {
      if (t >= st.dur - 0.05) {
        st.end = 0; // 最右端 = 到结尾
      } else {
        st.end = arRound(arClamp(t, arRound(st.start + 0.1), st.dur));
      }
    }
    render();
  }

  const el = $(ids.bar);
  el.addEventListener("pointerdown", (ev) => {
    if (!st.dur) return;
    ev.preventDefault();
    const id = ev.target.id;
    if (id === ids.hStart) {
      st.dragging = "start";
    } else if (id === ids.hEnd) {
      st.dragging = "end";
    } else {
      // 点在轨道/选区上：移动距离最近的一端
      const rect = $(ids.track).getBoundingClientRect();
      const t = arClamp((ev.clientX - rect.left) / rect.width, 0, 1) * st.dur;
      st.dragging = Math.abs(t - st.start) <= Math.abs(t - effEnd()) ? "start" : "end";
    }
    el.setPointerCapture(ev.pointerId);
    applyDrag(ev.clientX);
  });
  el.addEventListener("pointermove", (ev) => { if (st.dragging) applyDrag(ev.clientX); });
  const stop = () => { st.dragging = ""; };
  el.addEventListener("pointerup", stop);
  el.addEventListener("pointercancel", stop);

  return { st, render, setDuration, reset };
}

// 视频片段条：默认全段，选择视频文件后按视频时长初始化
const videoBar = createSegBar({
  bar: "cp-video-bar", track: "cp-video-track", selection: "cp-video-selection",
  hStart: "cp-video-h-start", hEnd: "cp-video-h-end",
  bubStart: "cp-video-bub-start", bubEnd: "cp-video-bub-end", foot: "cp-video-foot",
});
// 音频片段条：选择音频文件后按音频时长初始化
const audioBar = createSegBar({
  bar: "cp-audio-bar", track: "cp-audio-track", selection: "cp-audio-selection",
  hStart: "cp-audio-h-start", hEnd: "cp-audio-h-end",
  bubStart: "cp-audio-bub-start", bubEnd: "cp-audio-bub-end", foot: "cp-audio-foot",
});

function setAudioFile(path) {
  audioBar.reset();
  audioBar.path = path;
  if (!path) {
    $("cp-audio").value = "";
    $("cp-audio-info").textContent = "";
    return;
  }
  $("cp-audio").value = path;
  $("cp-audio-info").textContent = "正在读取音频时长…";
  GetAudioInfo(path).then((info) => {
    const dur = info && info.duration > 0 ? info.duration : 0;
    audioBar.setDuration(dur);
    $("cp-audio-info").textContent = dur > 0
      ? "音频总时长 " + dur.toFixed(1) + " 秒"
      : "无法读取音频时长，请确认文件有效";
  }).catch((e) => {
    $("cp-audio-info").textContent = "读取音频时长失败：" + e;
  });
}

$("cp-select-audio").addEventListener("click", async () => {
  const path = await SelectAudioFile();
  if (path) setAudioFile(path);
});
$("cp-clear-audio").addEventListener("click", () => setAudioFile(""));

// 输出格式变化时同步默认输出扩展名；WebM 不兼容 H.264，禁用硬件加速
$("cp-fmt").addEventListener("change", () => {
  const fmt = $("cp-fmt").value;
  const out = $("cp-output");
  if (out.value) out.value = out.value.replace(/\.[^.\\/]+$/, "." + fmt);
  const hw = $("cp-hw");
  if (fmt === "webm") {
    hw.value = "off";
    hw.disabled = true;
    log("提示：WebM 容器使用 VP9 编码，硬件加速（H.264/HEVC）不可用，已自动关闭", "warn");
  } else {
    hw.disabled = false;
  }
});

// ---------- 各功能执行 ----------
function disableButtons(disabled) {
  document.querySelectorAll("button").forEach((b) => {
    if (b.id === "rc-start" || b.id === "rc-stop") return; // 录屏单独控制
    b.disabled = disabled;
  });
}

async function runTask(fn, label) {
  disableButtons(true);
  setProgress(0);
  log("▶ " + label);
  try {
    const result = await fn();
    setProgress(100);
    log("✔ 完成：" + result, "ok");
    // 仅在软件内提示，不再弹出 Windows 原生对话框
    $("progText").textContent = "✔ " + label + "完成";
  } catch (e) {
    setProgress(0);
    log("✘ 失败：" + e, "err");
    $("progText").textContent = "✘ " + label + "失败（详见下方日志）";
  } finally {
    disableButtons(false);
  }
}

// 转码
$("tc-start").addEventListener("click", () => {
  const input = state.tc;
  if (!input) { log("请先选择输入文件", "err"); return; }
  let output = $("tc-output").value;
  if (!output) { output = defaultOut(input, "_transcoded", "." + $("tc-fmt").value); $("tc-output").value = output; }
  const opts = {
    vcodec: $("tc-vcodec").value,
    acodec: $("tc-acodec").value,
    resolution: $("tc-res").value,
    format: $("tc-fmt").value,
    hw: $("tc-hw").value,
    vbitrate: parseInt($("tc-vbr").value, 10) || 0,
    abitrate: parseInt($("tc-abr").value, 10) || 0,
    fps: parseFloat($("tc-fps").value) || 0,
    rotate: parseInt($("tc-rotate").value, 10) || 0,
    crop: $("tc-crop").value.trim(),
    colorspace: $("tc-colorspace").value,
    colorrange: $("tc-colorrange").value,
    threads: parseInt($("tc-threads").value, 10) || 0,
    hwMode: $("tc-hwmode").value,
    hwBitrate: 0, // 转码沿用「视频码率」输入框（vbitrate）作为目标码率
  };
  runTask(() => TranscodeEx(input, output, opts), "格式转码");
});

// 压缩
$("cp-start").addEventListener("click", () => {
  const input = state.cp;
  if (!input) { log("请先选择输入文件", "err"); return; }
  let output = $("cp-output").value;
  const fmt = $("cp-fmt").value;
  if (!output) { output = defaultOut(input, "_compressed", "." + fmt); $("cp-output").value = output; }
  const opts = {
    crf: parseInt($("cp-crf").value, 10) || 23,
    preset: $("cp-preset").value,
    resolution: $("cp-res").value,
    hw: fmt === "webm" ? "off" : $("cp-hw").value,
    abitrate: parseInt($("cp-abr").value, 10) || 0,
    fps: parseFloat($("cp-fps").value) || 0,
    colorspace: $("cp-colorspace").value,
    colorrange: $("cp-colorrange").value,
    threads: parseInt($("cp-threads").value, 10) || 0,
    hwMode: $("cp-hwmode").value,
    hwBitrate: parseInt($("cp-hwbr").value, 10) || 0,
    format: fmt,
    videoStart: videoBar.st.start,
    videoEnd: videoBar.st.end,
    audioFile: audioBar.path || "",
    audioStart: audioBar.st.start,
    audioEnd: audioBar.st.end,
  };
  runTask(() => CompressEx(input, output, opts), "视频压缩");
});
$("cp-crf").addEventListener("input", (e) => ($("cp-crf-val").textContent = e.target.value));

// 截取片段
$("tr-start").addEventListener("click", () => {
  const input = state.tr;
  if (!input) { log("请先选择输入文件", "err"); return; }
  let output = $("tr-output").value;
  if (!output) { output = defaultOut(input, "_clip", ".mp4"); $("tr-output").value = output; }
  const opts = {
    start: parseFloat($("tr-start").value) || 0,
    duration: parseFloat($("tr-duration").value) || 0,
    reencode: $("tr-reencode").checked,
    hw: $("tr-hw").value,
    crop: $("tr-crop").value.trim(),
    threads: parseInt($("tr-threads").value, 10) || 0,
    hwMode: $("tr-hwmode").value,
    hwBitrate: parseInt($("tr-hwbr").value, 10) || 0,
  };
  runTask(() => TrimEx(input, output, opts), "片段截取");
});

// ---- 截图 / GIF 模块 ----
// 单张截图
$("fr-start").addEventListener("click", () => {
  const input = state.sh;
  if (!input) { log("请先在「截图/GIF」页选择视频", "err"); return; }
  let output = $("fr-output").value;
  if (!output) { output = defaultOut(input, "_frame", ".png"); $("fr-output").value = output; }
  const t = parseFloat($("fr-time").value) || 0;
  runTask(() => ExtractFrame(input, output, t), "提取截图");
});

// 批量截图
$("bf-start").addEventListener("click", () => {
  const input = state.sh;
  if (!input) { log("请先在「截图/GIF」页选择视频", "err"); return; }
  let pat = $("bf-output").value.trim();
  if (!pat) { pat = defaultOut(input, "_thumb_%03d", ".png"); $("bf-output").value = pat; }
  const interval = parseFloat($("bf-int").value) || 1;
  const count = parseInt($("bf-count").value, 10) || 1;
  const width = parseInt($("bf-width").value, 10) || 0;
  runTask(() => ExtractFrames(input, pat, interval, count, width), "批量截图");
});
$("bf-default").addEventListener("click", () => {
  const input = state.sh;
  if (!input) { log("请先选择视频再生成默认命名", "err"); return; }
  $("bf-output").value = defaultOut(input, "_thumb_%03d", ".png");
});

// 视频转 GIF
$("gif-start").addEventListener("click", () => {
  const input = state.sh;
  if (!input) { log("请先在「截图/GIF」页选择视频", "err"); return; }
  let output = $("gif-output").value.trim();
  if (!output) { output = defaultOut(input, "_gif", ".gif"); $("gif-output").value = output; }
  const opts = {
    start: parseFloat($("gif-start").value) || 0,
    duration: parseFloat($("gif-dur").value) || 0,
    width: parseInt($("gif-width").value, 10) || 0,
    fps: parseInt($("gif-fps").value, 10) || 12,
    optimize: $("gif-opt").checked,
    loop: parseInt($("gif-loop").value, 10) || 0,
  };
  runTask(() => VideoToGif(input, output, opts), "视频转 GIF");
});

// ---- 视频合并 ----
function renderMergeList() {
  const box = $("mg-list");
  box.innerHTML = "";
  if (!mergeFiles.length) {
    box.innerHTML = '<div class="hint-inline">尚未添加文件</div>';
    return;
  }
  mergeFiles.forEach((f, i) => {
    const item = document.createElement("div");
    item.className = "file-item";
    const name = document.createElement("span");
    name.className = "file-name";
    name.textContent = (i + 1) + ". " + f;
    const del = document.createElement("button");
    del.className = "btn btn-sm";
    del.textContent = "移除";
    del.addEventListener("click", () => {
      mergeFiles.splice(i, 1);
      renderMergeList();
    });
    item.appendChild(name);
    item.appendChild(del);
    box.appendChild(item);
  });
}
$("mg-add").addEventListener("click", async () => {
  const p = await SelectInputFile();
  if (!p) return;
  if (!mergeFiles.includes(p)) {
    mergeFiles.push(p);
    renderMergeList();
  } else {
    log("该文件已在列表中", "err");
  }
});
$("mg-start").addEventListener("click", () => {
  if (mergeFiles.length < 2) { log("请至少添加 2 个视频文件", "err"); return; }
  let output = $("mg-output").value.trim();
  if (!output) { output = defaultOut(mergeFiles[0], "_merged", "." + $("mg-fmt").value); $("mg-output").value = output; }
  const opts = {
    method: $("mg-method").value,
    format: $("mg-fmt").value,
    vcodec: $("mg-vcodec").value,
    acodec: $("mg-acodec").value,
    resolution: $("mg-res").value,
    hw: $("mg-hw").value,
    threads: parseInt($("mg-threads").value, 10) || 0,
    hwMode: $("mg-hwmode").value,
    hwBitrate: parseInt($("mg-hwbr").value, 10) || 0,
  };
  runTask(() => MergeVideos(mergeFiles.slice(), output, opts), "视频合并");
});

// ---- 音轨替换 ----
$("au-start").addEventListener("click", () => {
  const video = state.au;
  if (!video) { log("请先选择视频文件", "err"); return; }
  let output = $("au-output").value.trim();
  if (!output) { output = defaultOut(video, "_audio", "." + $("au-fmt").value); $("au-output").value = output; }
  const remove = $("au-remove").checked;
  runTask(
    () => ReplaceAudio(video, state.auAudio, output, remove),
    remove ? "移除音轨" : "音轨替换"
  );
});

// ---- 音乐格式转换 ----
function syncMusicFields() {
  const fmt = $("mu-fmt").value;
  const noBitrate = fmt === "flac" || fmt === "wav" || fmt === "original";
  $("mu-bitrate").disabled = noBitrate;
  if (noBitrate) $("mu-bitrate").value = 0;
}
$("mu-fmt").addEventListener("change", syncMusicFields);
syncMusicFields();

$("mu-start").addEventListener("click", () => {
  const input = state.mu;
  if (!input) { log("请先选择音乐文件", "err"); return; }
  const fmt = $("mu-fmt").value;
  const ext = fmt === "original" ? (musicSrcFormat || "mp3") : fmt;
  let output = $("mu-output").value.trim();
  if (!output) {
    output = defaultOut(input, "_converted", "." + ext);
    $("mu-output").value = output;
  }
  const opts = {
    format: fmt,
    bitrate: parseInt($("mu-bitrate").value, 10) || 0,
    sampleRate: parseInt($("mu-sr").value, 10) || 0,
    channels: parseInt($("mu-ch").value, 10) || 0,
  };
  runTask(() => ConvertMusic(input, output, opts), "音乐格式转换");
});

// 批量转换：源目录下所有 NCM，输出到目标目录并保持同名
$("mu-batch-src-btn").addEventListener("click", async () => {
  const p = await SelectDirectory();
  if (p) { $("mu-batch-src").value = p; log("已选择源目录：" + p); }
});
$("mu-batch-out-btn").addEventListener("click", async () => {
  const p = await SelectDirectory();
  if (p) $("mu-batch-out").value = p;
});
$("mu-batch-start").addEventListener("click", () => {
  const src = $("mu-batch-src").value.trim();
  const out = $("mu-batch-out").value.trim();
  if (!src) { log("请先选择源目录", "err"); return; }
  if (!out) { log("请填写或选择输出目录", "err"); return; }
  const opts = {
    format: $("mu-fmt").value,
    bitrate: parseInt($("mu-bitrate").value, 10) || 0,
    sampleRate: parseInt($("mu-sr").value, 10) || 0,
    channels: parseInt($("mu-ch").value, 10) || 0,
  };
  runTask(() => BatchConvertMusic(src, out, opts), "批量音乐转换");
});

// ---- 屏幕录像 ----
let windowList = []; // 窗口列表（含坐标/尺寸），option 的 value 为数组下标
function refreshWindowList() {
  ListWindows().then((wins) => {
    windowList = wins || [];
    const sel = $("rc-window");
    const cur = sel.value;
    sel.innerHTML = '<option value="">（请选择一个窗口）</option>';
    windowList.forEach((w, i) => {
      const opt = document.createElement("option");
      opt.value = String(i);
      const label = w.title + "  (" + w.width + "×" + w.height + ")";
      opt.textContent = label.length > 60 ? label.slice(0, 60) + "…" : label;
      sel.appendChild(opt);
    });
    if (cur) sel.value = cur;
    log("已获取窗口列表：" + windowList.length + " 个");
  }).catch((e) => {
    log("获取窗口列表失败：" + e, "err");
  });
}
$("rc-source").addEventListener("change", (e) => {
  const v = e.target.value;
  $("rc-region").classList.toggle("hidden", v !== "region");
  $("rc-window-wrap").classList.toggle("hidden", v !== "window");
  if (v === "window") refreshWindowList();
});
$("rc-refresh-win").addEventListener("click", refreshWindowList);
$("rc-quality").addEventListener("change", (e) => {
  const q = e.target.value;
  if (q === "high") { $("rc-fps").value = 60; $("rc-vbr").value = 12000; }
  else if (q === "medium") { $("rc-fps").value = 30; $("rc-vbr").value = 6000; }
  else if (q === "low") { $("rc-fps").value = 15; $("rc-vbr").value = 2500; }
  // 自定义：不覆盖用户填写的值
});
let recording = false;
$("rc-start").addEventListener("click", () => {
  if (recording) return;
  const output = $("rc-output").value.trim();
  if (!output) { log("请先选择输出文件路径", "err"); return; }
  const source = $("rc-source").value;
  const opts = {
    source: source,
    windowTitle: "",
    offsetX: parseInt($("rc-x").value, 10) || 0,
    offsetY: parseInt($("rc-y").value, 10) || 0,
    width: parseInt($("rc-w").value, 10) || 0,
    height: parseInt($("rc-h").value, 10) || 0,
    fps: parseInt($("rc-fps").value, 10) || 30,
    quality: $("rc-quality").value,
    audioDevice: $("rc-audio").value,
    vcodec: $("rc-vcodec").value,
    vbitrate: parseInt($("rc-vbr").value, 10) || 0,
    threads: parseInt($("rc-threads").value, 10) || 0,
  };
  if (source === "window") {
    const idx = parseInt($("rc-window").value, 10);
    const w = windowList[idx];
    if (!w) {
      log("请先在下拉中选择要录制的窗口（可点刷新）", "err");
      return;
    }
    // 用窗口的真实矩形坐标作为抓取区域，保证只录该窗口
    opts.windowTitle = w.title;
    opts.offsetX = w.x;
    opts.offsetY = w.y;
    opts.width = w.width;
    opts.height = w.height;
  }
  StartScreenRecord(output, opts).then((msg) => {
    recording = true;
    $("rc-start").disabled = true;
    $("rc-stop").disabled = false;
    $("rc-timer").textContent = "00:00";
    $("rc-err").classList.add("hidden");
    log("▶ " + (msg || "开始录制"), "ok");
  }).catch((e) => {
    log("✘ 开始录制失败：" + e, "err");
  });
});
$("rc-stop").addEventListener("click", () => {
  if (!recording) return;
  StopScreenRecord().then((msg) => {
    log("■ " + (msg || "正在停止…"));
  }).catch((e) => {
    log("✘ 停止失败：" + e, "err");
  });
});

// 录制结束事件（成功或失败都会触发，带明确结果）
function onRecDone(res) {
  recording = false;
  $("rc-start").disabled = false;
  $("rc-stop").disabled = true;
  $("rc-timer").textContent = "00:00";
  setProgress(0);
  const ok = res && res.ok;
  const msg = (res && res.msg) || "";
  if (ok) {
    setProgressText("录制已保存");
    log("✔ " + msg, "ok");
  } else {
    setProgressText("录制失败");
    log("✘ " + msg, "err");
    const errEl = $("rc-err");
    errEl.textContent = "录制失败：" + msg;
    errEl.classList.remove("hidden");
  }
}

// ---------- 初始化 ----------
document.querySelectorAll(".nav-item").forEach((b) =>
  b.addEventListener("click", () => switchView(b.dataset.view))
);

function waitForWails(timeoutMs = 8000) {
  return new Promise((resolve, reject) => {
    const start = Date.now();
    const tick = () => {
      if (window.go && window.go.main && window.go.main.App && window.runtime) {
        resolve();
      } else if (Date.now() - start > timeoutMs) {
        reject(new Error("Wails 运行时未就绪"));
      } else {
        setTimeout(tick, 120);
      }
    };
    tick();
  });
}

function withTimeout(promise, ms, label) {
  return Promise.race([
    promise,
    new Promise((_, rej) => setTimeout(() => rej(new Error(label + "超时")), ms)),
  ]);
}

async function boot() {
  try { EventsOn("progress", (pct) => setProgress(pct)); } catch (e) {}
  // 后端自动回退等提示（例如 GPU 编码不可用改走 CPU）
  try { EventsOn("notice", (msg) => log("⚠ " + msg, "warn")); } catch (e) {}
  // 批量转换逐文件日志
  try { EventsOn("batchlog", (o) => { if (o && o.text) log(o.text, o.type || ""); }); } catch (e) {}
  // 录制计时事件（仅正数=已录制秒数）
  try {
    EventsOn("recprogress", (sec) => {
      if (typeof sec === "number" && sec >= 0) {
        $("rc-timer").textContent = fmtClock(sec);
        setProgressText("录制中 " + fmtClock(sec));
      }
    });
  } catch (e) {}
  // 录制结束事件（成功或失败都会触发，带明确结果）
  try {
    EventsOn("recdone", (res) => onRecDone(res));
  } catch (e) {}

  const el = $("ffStatus");
  try {
    const st = await withTimeout(Status(), 8000, "ffmpeg 检测");
    if (st.ffmpeg && st.ffprobe) {
      el.textContent = "✅ ffmpeg / ffprobe 已就绪";
      el.className = "ff-status ok";
    } else {
      el.textContent = "⚠️ 未检测到 ffmpeg，请将 ffmpeg.exe 放在程序目录";
      el.className = "ff-status bad";
      log("未检测到 ffmpeg，请在程序目录放置 ffmpeg.exe 与 ffprobe.exe", "err");
    }
  } catch (e) {
    el.textContent = "⚠️ 无法连接后端：" + e.message;
    el.className = "ff-status bad";
    log("后端连接失败：" + e.message, "err");
  }

  try {
    HW = await withTimeout(DetectHardware(), 10000, "GPU 检测");
  } catch (e) {
    HW = { encoders: [], gpus: [] };
    $("gpuStatus").textContent = "GPU 检测失败（可手动选择硬件编码）";
    log("GPU 检测失败：" + e.message, "err");
  }
  populateHardwareUI();
  // 重建硬件下拉后，重新同步各模块的启用/禁用状态
  ENCODE_MODULES.forEach((p) => syncEncodeFields(p));

  // 填充麦克风设备列表
  try {
    const devs = await withTimeout(ListAudioDevices(), 8000, "音频设备检测");
    const sel = $("rc-audio");
    sel.innerHTML = '<option value="">不录制</option>';
    (devs || []).forEach((d) => {
      const opt = document.createElement("option");
      opt.value = d;
      opt.textContent = d;
      sel.appendChild(opt);
    });
    if (devs && devs.length) log("检测到麦克风：" + devs.length + " 个");
  } catch (e) {
    log("音频设备检测失败：" + e.message, "err");
  }

  log("程序已启动");
}

function setProgressText(t) {
  $("progText").textContent = t;
}

renderMergeList();
waitForWails()
  .then(boot)
  .catch((e) => {
    const el = $("ffStatus");
    if (el) {
      el.textContent = "⚠️ 程序启动失败：" + e.message;
      el.className = "ff-status bad";
    }
    const g = $("gpuStatus");
    if (g) g.textContent = "请重启程序重试";
  });
