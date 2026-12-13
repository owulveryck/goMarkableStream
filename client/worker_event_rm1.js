// reMarkable 1 pen events. Loaded by worker_event_processing.js with
// importScripts, and only on that device. Uses that worker's globals.
//
// The handling follows rmview (bordaigorl/rmview): proximity comes from
// BTN_TOOL_PEN, hover and writing are told apart by pressure, and a position
// is only emitted once both coordinates of it have arrived.

const RM1_PRESSURE_THRESHOLD = 1000;
const RM1_EV_KEY = 1;
const RM1_EV_ABS = 3;
const RM1_BTN_TOOL_PEN = 320;
const RM1_ABS_Y = 0; // the digitizer is rotated: code 0 is the screen's Y axis
const RM1_ABS_X = 1;
const RM1_ABS_PRESSURE = 24;
const RM1_ABS_DISTANCE = 25;

let rm1NewX = false;
let rm1NewY = false;
let rm1RawX = 0;
let rm1RawY = 0;

function handleRM1PenEvent(message) {
	if (message.Type === RM1_EV_KEY && message.Code === RM1_BTN_TOOL_PEN) {
		if (message.Value === 0) {
			// Pen left the screen's range
			draw = false;
			postMessage({ type: 'clear' });
		} else {
			draw = true;
		}
		return;
	}

	if (message.Type !== RM1_EV_ABS) {
		return;
	}

	if (message.Code === RM1_ABS_PRESSURE) {
		if (message.Value > RM1_PRESSURE_THRESHOLD) {
			// Pen is writing: the frame stream shows the stroke, hide the pointer
			draw = false;
			postMessage({ type: 'clear' });
		} else {
			draw = true;
		}
		return;
	}
	if (message.Code === RM1_ABS_DISTANCE) {
		draw = true;
	}

	if (message.Code === RM1_ABS_X) {
		rm1RawX = message.Value;
		rm1NewX = true;
	} else if (message.Code === RM1_ABS_Y) {
		rm1RawY = message.Value;
		rm1NewY = true;
	}
	if (!rm1NewX || !rm1NewY) {
		return;
	}
	rm1NewX = false;
	rm1NewY = false;

	// Digitizer units to screen pixels, with the Y axis inverted.
	const yInverted = maxYValue - rm1RawY;
	const scaling = Math.max(width / maxXValue, height / maxYValue);
	const nativeX = scaling * (rm1RawX - (maxXValue - width / scaling) / 2);
	const nativeY = scaling * (yInverted - (maxYValue - height / scaling) / 2);

	// The reMarkable 1 screen is natively portrait, so the unrotated view is
	// the one the rest of the client calls "not portrait".
	if (!portrait) {
		latestX = nativeX;
		latestY = nativeY;
	} else {
		latestX = (1 - nativeY / height) * width;
		latestY = (nativeX / width) * height;
	}

	if (!draw) {
		return;
	}
	const dx = Math.abs(latestX - lastSentX);
	const dy = Math.abs(latestY - lastSentY);
	if (dx < MIN_DELTA && dy < MIN_DELTA) return;

	if (!pendingUpdate) {
		pendingUpdate = true;
		setTimeout(() => {
			postMessage({ type: 'update', X: latestX, Y: latestY });
			lastSentX = latestX;
			lastSentY = latestY;
			pendingUpdate = false;
		}, 16);
	}
}
