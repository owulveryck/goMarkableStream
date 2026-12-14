// WebGL initialization
// Use -10,-10 as the default laser coordinate (off-screen) to hide the pointer initially
let laserX = -10;
let laserY = -10;
const MAX_TRAIL_POINTS = 8;
let trailPositions = [];  // Array of {x, y, timestamp}
let trailEnabled = true;  // Toggle for trail feature
const gl = canvas.getContext('webgl', {
    antialias: true,
    preserveDrawingBuffer: true,  // Important for proper rendering
    alpha: true                   // Enable transparency
});

// Check for anisotropic filtering extension
const anisoExt = gl.getExtension('EXT_texture_filter_anisotropic') ||
                 gl.getExtension('MOZ_EXT_texture_filter_anisotropic') ||
                 gl.getExtension('WEBKIT_EXT_texture_filter_anisotropic');

let maxAnisotropy = 1;
if (anisoExt) {
	maxAnisotropy = gl.getParameter(anisoExt.MAX_TEXTURE_MAX_ANISOTROPY_EXT);
	console.log('Anisotropic filtering available, max:', maxAnisotropy);
}

if (!gl) {
	// Wait for DOM to be ready, then show styled error
	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', () => {
			showConnectionError('WebGL is not supported by your browser. Please use a modern browser with WebGL support.', false);
		});
	} else {
		showConnectionError('WebGL is not supported by your browser. Please use a modern browser with WebGL support.', false);
	}
}

// Vertex shader program
const vsSource = `
attribute vec4 aVertexPosition;
attribute vec2 aTextureCoord;
uniform mat4 uRotationMatrix;
uniform float uScaleFactor;
varying highp vec2 vTextureCoord;

void main(void) {
    // Apply scaling and rotation transformations
    gl_Position = uRotationMatrix * vec4(aVertexPosition.xy * uScaleFactor, aVertexPosition.zw);
    
    // Pass texture coordinates to fragment shader
    vTextureCoord = aTextureCoord;
}
`;

// Framebuffer channel order.
// RM2 firmware 3.24+ and the Paper Pro deliver BGRA, but WebGL1 has no BGRA
// texture format. Rather than swizzling 10MB per frame on the CPU, we upload
// the bytes as-is and swap the red and blue channels in the shader, which is
// free on the GPU.
const texSwizzle = useBGRA ? '.bgra' : '';

// Presentation mode: a page is embedded underneath the canvas with ?present=
// and the drawing is an overlay on it. The tablet's framebuffer has no notion
// of transparency (its paper is opaque white), so the paper is removed here.
//
// Each pixel is treated as ink over white paper, and split back into the two:
// the amount of ink becomes the alpha, and what is left once the white is
// taken away becomes the colour. Black ink stays opaque black, paper becomes
// fully transparent, and the greys of an anti-aliased stroke edge become
// partly transparent black instead of a pale fringe. Drawn back over white
// this gives the original pixel exactly, so nothing is lost; drawn over a
// slide, the slide shows wherever the paper was.
//
// Colours are premultiplied by alpha from here on, which is what the browser
// expects from a WebGL canvas. A texel that is already transparent is handled
// by the same formula (it is composited over white first).
const presentationMode = !!getQueryParam('present');
const overlayTexel = presentationMode ? `
    vec3 onPaper = texColor.rgb + (1.0 - texColor.a);
    float paper = min(onPaper.r, min(onPaper.g, onPaper.b));
    texColor = vec4(onPaper - paper, 1.0 - paper);` : '';
// The pointer is opaque red fading out at its edge. Over a transparent
// background that has to be a premultiplied blend.
const laserPointer = presentationMode
    ? 'finalColor = mix(finalColor, vec4(LASER_COLOR, 1.0), fade);'
    : 'finalColor = vec4(LASER_COLOR, fade);';

// Fragment shader program
const fsSource = `
precision highp float;

varying highp vec2 vTextureCoord;
uniform sampler2D uSampler;
uniform float uLaserX;
uniform float uLaserY;

const int MAX_TRAIL_POINTS = 8;
uniform float uTrailX[MAX_TRAIL_POINTS];
uniform float uTrailY[MAX_TRAIL_POINTS];
uniform int uTrailCount;

const float LASER_RADIUS = 6.0;
const float LASER_EDGE_SOFTNESS = 2.0;
const vec3 LASER_COLOR = vec3(1.0, 0.0, 0.0);

void main(void) {
    vec4 texColor = texture2D(uSampler, vTextureCoord)${texSwizzle};${overlayTexel}
    vec4 finalColor = texColor;

    // Render trail points (oldest to newest, back to front)
    for (int i = 0; i < MAX_TRAIL_POINTS; i++) {
        if (i >= uTrailCount) break;

        float x = uTrailX[i];
        float y = uTrailY[i];

        if (x > 0.0 && y > 0.0) {
            float dx = gl_FragCoord.x - x;
            float dy = gl_FragCoord.y - y;
            float distance = sqrt(dx * dx + dy * dy);

            // Exponential fade for more laser-like appearance
            // i=0 is oldest (should be faint), higher i is newer (should be bright)
            float normalizedPosition = float(i) / max(1.0, float(uTrailCount - 1));
            float baseOpacity = pow(normalizedPosition, 3.0);  // Exponential increase

            // Smaller trail radius (3px vs 8px for main pointer)
            const float TRAIL_RADIUS = 3.0;
            const float TRAIL_EDGE = 1.0;

            if (distance < TRAIL_RADIUS + TRAIL_EDGE) {
                // Smooth anti-aliased edge
                float fade = smoothstep(TRAIL_RADIUS - TRAIL_EDGE, TRAIL_RADIUS + TRAIL_EDGE, distance);
                float alpha = (1.0 - fade) * baseOpacity;
                finalColor = mix(finalColor, vec4(LASER_COLOR, 1.0), alpha);
            }
        }
    }

    // Current laser pointer (main pointer, rendered last for highest priority)
    if (uLaserX > 0.0 && uLaserY > 0.0) {
        float dx = gl_FragCoord.x - uLaserX;
        float dy = gl_FragCoord.y - uLaserY;
        float distance = sqrt(dx * dx + dy * dy);

        if (distance < 8.0) {
            float fade = 1.0 - smoothstep(6.0, 8.0, distance);
            ${laserPointer}
        }
    }

    gl_FragColor = finalColor;
}
`;

function makeRotationZMatrix(angleInDegrees) {
	var angleInRadians = angleInDegrees * Math.PI / 180;
	var s = Math.sin(angleInRadians);
	var c = Math.cos(angleInRadians);

	return [
		c, -s, 0, 0,
		s, c, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1
	];
}

// Initialize a shader program
function initShaderProgram(gl, vsSource, fsSource) {
	const vertexShader = loadShader(gl, gl.VERTEX_SHADER, vsSource);
	const fragmentShader = loadShader(gl, gl.FRAGMENT_SHADER, fsSource);

	const shaderProgram = gl.createProgram();
	gl.attachShader(shaderProgram, vertexShader);
	gl.attachShader(shaderProgram, fragmentShader);
	gl.linkProgram(shaderProgram);

	if (!gl.getProgramParameter(shaderProgram, gl.LINK_STATUS)) {
		console.error('Unable to initialize shader program:', gl.getProgramInfoLog(shaderProgram));
		showConnectionError('Unable to initialize graphics. Your browser may not support the required WebGL features.', false);
		return null;
	}

	return shaderProgram;
}

// Creates a shader of the given type, uploads the source and compiles it.
	function loadShader(gl, type, source) {
		const shader = gl.createShader(type);
		gl.shaderSource(shader, source);
		gl.compileShader(shader);

		if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
			console.error('Shader compilation error:', gl.getShaderInfoLog(shader));
			showConnectionError('Unable to compile graphics shaders. Your browser may not support the required WebGL features.', false);
			gl.deleteShader(shader);
			return null;
		}

		return shader;
	}

const shaderProgram = initShaderProgram(gl, vsSource, fsSource);

// Collect all the info needed to use the shader program.
	// Look up locations of attributes and uniforms used by our shader
const programInfo = {
	program: shaderProgram,
	attribLocations: {
		vertexPosition: gl.getAttribLocation(shaderProgram, 'aVertexPosition'),
		textureCoord: gl.getAttribLocation(shaderProgram, 'aTextureCoord'),
	},
	uniformLocations: {
		uSampler: gl.getUniformLocation(shaderProgram, 'uSampler'),
        uLaserX: gl.getUniformLocation(shaderProgram, 'uLaserX'),
        uLaserY: gl.getUniformLocation(shaderProgram, 'uLaserY'),
        uTrailX: gl.getUniformLocation(shaderProgram, 'uTrailX'),
        uTrailY: gl.getUniformLocation(shaderProgram, 'uTrailY'),
        uTrailCount: gl.getUniformLocation(shaderProgram, 'uTrailCount'),
	},
};

// Create a buffer for the square's positions.
	const positionBuffer = gl.createBuffer();

// Select the positionBuffer as the one to apply buffer operations to from here out.
	gl.bindBuffer(gl.ARRAY_BUFFER, positionBuffer);

// Now create an array of positions for the square.
	const positions = [
		1.0, 1.0,
		-1.0, 1.0,
		1.0, -1.0,
		-1.0, -1.0,
	];

// Pass the list of positions into WebGL to build the shape.
	gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(positions), gl.STATIC_DRAW);

// Set up texture coordinates for the rectangle
const textureCoordBuffer = gl.createBuffer();
gl.bindBuffer(gl.ARRAY_BUFFER, textureCoordBuffer);

const textureCoordinates = getTextureCoordinates();

function getTextureCoordinates() {
    if (TextureFlipped) {
        // Paper Pro style or RM2 firmware 3.24+ (portrait orientation)
        return [
			1.0, 0.0,
			0.0, 0.0,
			1.0, 1.0,
			0.0, 1.0,
		];
    } else {
        // Legacy RM2 style (pre-3.24, landscape orientation)
        return [
			1.0, 1.0,
			0.0, 1.0,
			1.0, 0.0,
			0.0, 0.0,
		];
    }
}

gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(textureCoordinates), gl.STATIC_DRAW);

// Create a texture.
	const texture = gl.createTexture();
gl.bindTexture(gl.TEXTURE_2D, texture);


// Set the parameters so we can render any size image.
gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
// To apply a smoothing algorithm, you'll likely want to adjust the texture filtering parameters in your WebGL setup.
// For smoothing, typically gl.LINEAR is used for both gl.TEXTURE_MIN_FILTER and gl.TEXTURE_MAG_FILTER
gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
// gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
// gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);

// Enable anisotropic filtering if available
if (anisoExt) {
	gl.texParameterf(gl.TEXTURE_2D, anisoExt.TEXTURE_MAX_ANISOTROPY_EXT, maxAnisotropy);
	console.log('Anisotropic filtering enabled with max samples:', maxAnisotropy);
}

// Upload the image into the texture.
let imageData = new ImageData(screenWidth, screenHeight);
gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, imageData);

// Draw the scene
function drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture) {
	// Handle canvas resize for proper rendering
	if (resizeGLCanvas(gl.canvas)) {
		gl.viewport(0, 0, gl.canvas.width, gl.canvas.height);
	}
	
	// Set background color
	gl.clearColor(0.98, 0.98, 0.98, 0.25);
	
	// Enable alpha blending for transparency
	gl.enable(gl.BLEND);
	gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);

	if (presentationMode) {
		// The shader output is already what the page compositor needs: clear to
		// transparent instead of the tint, and write the frame without blending
		// it into that background.
		gl.clearColor(0.0, 0.0, 0.0, 0.0);
		gl.disable(gl.BLEND);
	}
	
	// Setup depth buffer
	gl.clearDepth(1.0);
	gl.enable(gl.DEPTH_TEST);
	gl.depthFunc(gl.LEQUAL);

	// Clear the canvas before we start drawing on it.
	gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);

	// Tell WebGL to use our program when drawing
	gl.useProgram(programInfo.program);

	// Set the shader attributes
	gl.bindBuffer(gl.ARRAY_BUFFER, positionBuffer);
	gl.vertexAttribPointer(programInfo.attribLocations.vertexPosition, 2, gl.FLOAT, false, 0, 0);
	gl.enableVertexAttribArray(programInfo.attribLocations.vertexPosition);

	gl.bindBuffer(gl.ARRAY_BUFFER, textureCoordBuffer);
	gl.vertexAttribPointer(programInfo.attribLocations.textureCoord, 2, gl.FLOAT, false, 0, 0);
	gl.enableVertexAttribArray(programInfo.attribLocations.textureCoord);

	// Tell WebGL we want to affect texture unit 0
	gl.activeTexture(gl.TEXTURE0);

	// Bind the texture to texture unit 0
	gl.bindTexture(gl.TEXTURE_2D, texture);

	// Tell the shader we bound the texture to texture unit 0
	gl.uniform1i(programInfo.uniformLocations.uSampler, 0);

	// Set the laser coordinates
    gl.uniform1f(programInfo.uniformLocations.uLaserX, laserX);
    gl.uniform1f(programInfo.uniformLocations.uLaserY, laserY);

	// Set trail positions
	const trailX = new Float32Array(MAX_TRAIL_POINTS);
	const trailY = new Float32Array(MAX_TRAIL_POINTS);

	for (let i = 0; i < trailPositions.length; i++) {
		trailX[i] = trailPositions[i].x;
		trailY[i] = trailPositions[i].y;
	}

	gl.uniform1fv(programInfo.uniformLocations.uTrailX, trailX);
	gl.uniform1fv(programInfo.uniformLocations.uTrailY, trailY);
	gl.uniform1i(programInfo.uniformLocations.uTrailCount, trailPositions.length);

	gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
}

drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture);

// Update texture
function updateTexture(newRawData, shouldRotate, scaleFactor) {
	// No CPU-side channel swap: BGRA is handled by the fragment shader swizzle.
	gl.bindTexture(gl.TEXTURE_2D, texture);
	gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, screenWidth, screenHeight, gl.RGBA, gl.UNSIGNED_BYTE, newRawData);

	// Set rotation
	const uRotationMatrixLocation = gl.getUniformLocation(shaderProgram, 'uRotationMatrix');
	const rotationMatrix = shouldRotate ? makeRotationZMatrix(90) : makeRotationZMatrix(0);
	gl.uniformMatrix4fv(uRotationMatrixLocation, false, rotationMatrix);

	// Set scaling
	const uScaleFactorLocation = gl.getUniformLocation(shaderProgram, 'uScaleFactor');
	gl.uniform1f(uScaleFactorLocation, scaleFactor);

	drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture);
}

// Redraw scene with current texture (for rotation changes without new frame data)
function redrawScene(shouldRotate, scaleFactor) {
    const uRotationMatrixLocation = gl.getUniformLocation(shaderProgram, 'uRotationMatrix');
    const rotationMatrix = shouldRotate ? makeRotationZMatrix(90) : makeRotationZMatrix(0);
    gl.uniformMatrix4fv(uRotationMatrixLocation, false, rotationMatrix);

    const uScaleFactorLocation = gl.getUniformLocation(shaderProgram, 'uScaleFactor');
    gl.uniform1f(uScaleFactorLocation, scaleFactor);

    drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture);
}

// Let's create a function that resizes the canvas element.
// This function will adjust the canvas's width and height attributes based on its display size, which can be set using CSS or directly in JavaScript.
function resizeGLCanvas(canvas) {
	// Get device pixel ratio for high-DPI displays
	const dpr = window.devicePixelRatio || 1;

	const displayWidth = canvas.clientWidth;
	const displayHeight = canvas.clientHeight;

	// Calculate backing store size with DPR
	const width = Math.floor(displayWidth * dpr);
	const height = Math.floor(displayHeight * dpr);

	// Check if the canvas size is different from its display size
	if (canvas.width !== width || canvas.height !== height) {
		// Make the canvas the same size as its backing store
		canvas.width = width;
		canvas.height = height;
		return true; // indicates that the size was changed
	}

	return false; // indicates no change in size
}

// Direct laser pointer position - no animation for more reliability
function updateLaserPosition(x, y) {
    // Check if laser is disabled
    if (!laserEnabled) {
        laserX = -10;
        laserY = -10;
        trailPositions = [];
        return;
    }

    // If x and y are valid positive values
    if (x > 0 && y > 0) {
        // Position is now directly proportional to canvas size
        const scaledX = x * (gl.canvas.width / screenWidth);
        const scaledY = gl.canvas.height - (y * (gl.canvas.height / screenHeight));

        laserX = scaledX;
        laserY = scaledY;

        // Add to trail if enabled and position changed significantly
        if (trailEnabled) {
            const lastPos = trailPositions[trailPositions.length - 1];
            const moved = !lastPos ||
                Math.abs(scaledX - lastPos.x) > 2 ||
                Math.abs(scaledY - lastPos.y) > 2;

            if (moved) {
                trailPositions.push({
                    x: scaledX,
                    y: scaledY,
                    timestamp: Date.now()
                });

                // Keep only last N positions
                if (trailPositions.length > MAX_TRAIL_POINTS) {
                    trailPositions.shift();
                }
            }
        }
    } else {
        // Hide the pointer by moving it off-screen
        laserX = -10;
        laserY = -10;
        // Clear trail when pointer hidden
        trailPositions = [];
    }

    // Redraw immediately
    drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture);
}

// Clear laser pointer (hide it off-screen)
function clearLaser() {
    laserX = -10;
    laserY = -10;
    trailPositions = [];
    drawScene(gl, programInfo, positionBuffer, textureCoordBuffer, texture);
}

