export namespace main {
	
	export class AudioInfo {
	    path: string;
	    duration: number;
	
	    static createFrom(source: any = {}) {
	        return new AudioInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.duration = source["duration"];
	    }
	}
	export class CompressOpts {
	    crf: number;
	    preset: string;
	    resolution: string;
	    hw: string;
	    abitrate: number;
	    fps: number;
	    colorspace: string;
	    colorrange: string;
	    threads: number;
	    hwMode: string;
	    hwBitrate: number;
	    format: string;
	    audioFile: string;
	    audioStart: number;
	    audioEnd: number;
	    videoStart: number;
	    videoEnd: number;
	
	    static createFrom(source: any = {}) {
	        return new CompressOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.crf = source["crf"];
	        this.preset = source["preset"];
	        this.resolution = source["resolution"];
	        this.hw = source["hw"];
	        this.abitrate = source["abitrate"];
	        this.fps = source["fps"];
	        this.colorspace = source["colorspace"];
	        this.colorrange = source["colorrange"];
	        this.threads = source["threads"];
	        this.hwMode = source["hwMode"];
	        this.hwBitrate = source["hwBitrate"];
	        this.format = source["format"];
	        this.audioFile = source["audioFile"];
	        this.audioStart = source["audioStart"];
	        this.audioEnd = source["audioEnd"];
	        this.videoStart = source["videoStart"];
	        this.videoEnd = source["videoEnd"];
	    }
	}
	export class GifOpts {
	    start: number;
	    duration: number;
	    width: number;
	    fps: number;
	    optimize: boolean;
	    loop: number;
	
	    static createFrom(source: any = {}) {
	        return new GifOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.duration = source["duration"];
	        this.width = source["width"];
	        this.fps = source["fps"];
	        this.optimize = source["optimize"];
	        this.loop = source["loop"];
	    }
	}
	export class MergeOpts {
	    method: string;
	    format: string;
	    vcodec: string;
	    acodec: string;
	    resolution: string;
	    hw: string;
	    threads: number;
	    hwMode: string;
	    hwBitrate: number;
	
	    static createFrom(source: any = {}) {
	        return new MergeOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method = source["method"];
	        this.format = source["format"];
	        this.vcodec = source["vcodec"];
	        this.acodec = source["acodec"];
	        this.resolution = source["resolution"];
	        this.hw = source["hw"];
	        this.threads = source["threads"];
	        this.hwMode = source["hwMode"];
	        this.hwBitrate = source["hwBitrate"];
	    }
	}
	export class MusicOpts {
	    format: string;
	    bitrate: number;
	    sampleRate: number;
	    channels: number;
	
	    static createFrom(source: any = {}) {
	        return new MusicOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.bitrate = source["bitrate"];
	        this.sampleRate = source["sampleRate"];
	        this.channels = source["channels"];
	    }
	}
	export class NcmInfo {
	    title: string;
	    artist: string;
	    album: string;
	    format: string;
	    duration: number;
	
	    static createFrom(source: any = {}) {
	        return new NcmInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.album = source["album"];
	        this.format = source["format"];
	        this.duration = source["duration"];
	    }
	}
	export class RecordOpts {
	    source: string;
	    windowTitle: string;
	    offsetX: number;
	    offsetY: number;
	    width: number;
	    height: number;
	    fps: number;
	    quality: string;
	    audioDevice: string;
	    vcodec: string;
	    vbitrate: number;
	    threads: number;
	
	    static createFrom(source: any = {}) {
	        return new RecordOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.windowTitle = source["windowTitle"];
	        this.offsetX = source["offsetX"];
	        this.offsetY = source["offsetY"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.fps = source["fps"];
	        this.quality = source["quality"];
	        this.audioDevice = source["audioDevice"];
	        this.vcodec = source["vcodec"];
	        this.vbitrate = source["vbitrate"];
	        this.threads = source["threads"];
	    }
	}
	export class TranscodeOpts {
	    vcodec: string;
	    acodec: string;
	    resolution: string;
	    format: string;
	    hw: string;
	    vbitrate: number;
	    abitrate: number;
	    fps: number;
	    rotate: number;
	    crop: string;
	    colorspace: string;
	    colorrange: string;
	    threads: number;
	    hwMode: string;
	    hwBitrate: number;
	
	    static createFrom(source: any = {}) {
	        return new TranscodeOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vcodec = source["vcodec"];
	        this.acodec = source["acodec"];
	        this.resolution = source["resolution"];
	        this.format = source["format"];
	        this.hw = source["hw"];
	        this.vbitrate = source["vbitrate"];
	        this.abitrate = source["abitrate"];
	        this.fps = source["fps"];
	        this.rotate = source["rotate"];
	        this.crop = source["crop"];
	        this.colorspace = source["colorspace"];
	        this.colorrange = source["colorrange"];
	        this.threads = source["threads"];
	        this.hwMode = source["hwMode"];
	        this.hwBitrate = source["hwBitrate"];
	    }
	}
	export class TrimOpts {
	    start: number;
	    duration: number;
	    reencode: boolean;
	    hw: string;
	    crop: string;
	    threads: number;
	    hwMode: string;
	    hwBitrate: number;
	
	    static createFrom(source: any = {}) {
	        return new TrimOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.duration = source["duration"];
	        this.reencode = source["reencode"];
	        this.hw = source["hw"];
	        this.crop = source["crop"];
	        this.threads = source["threads"];
	        this.hwMode = source["hwMode"];
	        this.hwBitrate = source["hwBitrate"];
	    }
	}
	export class VideoInfo {
	    path: string;
	    format: string;
	    duration: number;
	    sizeBytes: number;
	    width: number;
	    height: number;
	    videoCodec: string;
	    audioCodec: string;
	    bitrate: number;
	    fps: number;
	
	    static createFrom(source: any = {}) {
	        return new VideoInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.format = source["format"];
	        this.duration = source["duration"];
	        this.sizeBytes = source["sizeBytes"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.videoCodec = source["videoCodec"];
	        this.audioCodec = source["audioCodec"];
	        this.bitrate = source["bitrate"];
	        this.fps = source["fps"];
	    }
	}
	export class WindowInfo {
	    title: string;
	    x: number;
	    y: number;
	    width: number;
	    height: number;
	
	    static createFrom(source: any = {}) {
	        return new WindowInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}

}

