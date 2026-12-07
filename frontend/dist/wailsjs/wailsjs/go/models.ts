export namespace main {
	
	export class CompressOpts {
	    crf: number;
	    preset: string;
	    resolution: string;
	    hw: string;
	    abitrate: number;
	    fps: number;
	    colorspace: string;
	    colorrange: string;
	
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
	    }
	}
	export class TrimOpts {
	    start: number;
	    duration: number;
	    reencode: boolean;
	    hw: string;
	    crop: string;
	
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

