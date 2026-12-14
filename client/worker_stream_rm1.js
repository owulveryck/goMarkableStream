// reMarkable 1 frame rendering. Loaded by worker_stream_processing.js with
// importScripts, and only on that device.
//
// The reMarkable 1 framebuffer is 16-bit RGB565, little-endian. The server
// streams it as it is: the delta decoder keeps previousFrame in RGB565 (it
// copies bytes and does not care what they mean), and the frame is converted
// to the RGBA the texture expects here, once per update.

wireBytesPerPixel = 2;

// Little-endian check: the lookup table is written through a Uint32Array view
// of the RGBA bytes, so the packing depends on byte order.
const rm1LittleEndian = new Uint8Array(new Uint32Array([1]).buffer)[0] === 1;

function rm1PackRGBA(r, g, b, a) {
	return rm1LittleEndian
		? ((a << 24) | (b << 16) | (g << 8) | r) >>> 0
		: ((r << 24) | (g << 16) | (b << 8) | a) >>> 0;
}

// Channel sum above which a pixel counts as paper (an average over 245).
const RM1_PAPER_THRESHOLD = 737;

// One RGBA value for each of the 65,536 RGB565 values. The high bits of each
// channel are replicated into the low ones so that full intensity maps to 255.
//
// In presentation mode (a page embedded underneath with ?present=) paper is
// fully transparent, so the page shows through wherever there is no ink.
// Transparent is (0,0,0,0) and ink is opaque: both are valid premultiplied
// colours, and so is any blend of the two the texture filter produces.
const rm1RGB565ToRGBA = new Uint32Array(65536);
function rm1BuildRGB565Table(transparentPaper) {
	for (let px = 0; px < 65536; px++) {
		const r5 = px >> 11;
		const g6 = (px >> 5) & 0x3F;
		const b5 = px & 0x1F;
		const r = (r5 << 3) | (r5 >> 2);
		const g = (g6 << 2) | (g6 >> 4);
		const b = (b5 << 3) | (b5 >> 2);
		rm1RGB565ToRGBA[px] = (transparentPaper && r + g + b > RM1_PAPER_THRESHOLD)
			? rm1PackRGBA(0, 0, 0, 0)
			: rm1PackRGBA(r, g, b, 255);
	}
}

// Called by worker_stream_processing.js with the 'init' message.
function rm1Init(options) {
	rm1BuildRGB565Table(!!options.presentMode);
}

let rm1ImageData32 = null;
let rm1ImageBuffer = null;

renderFrame = (imageData) => {
	if (rm1ImageBuffer !== imageData.buffer) {
		rm1ImageBuffer = imageData.buffer;
		rm1ImageData32 = new Uint32Array(imageData.buffer, imageData.byteOffset, imageData.byteLength >> 2);
	}
	const src = previousFrame;
	const dst = rm1ImageData32;
	const lut = rm1RGB565ToRGBA;
	for (let i = 0, n = dst.length; i < n; i++) {
		const b = i << 1;
		dst[i] = lut[src[b] | (src[b + 1] << 8)];
	}
};
