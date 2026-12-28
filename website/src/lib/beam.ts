// The home hero's beam: a stream of light that falls onto the board's frame, flares into a dotted skirt just above it,
// runs along the frame's top edge like water and pours off both its corners, in smoky ember haze. One fragment shader,
// plain WebGL; the canvas is screen-blended over the hero, so it only ever adds light.

const FRAG = `
precision highp float;
uniform vec2 uRes;
uniform float uDpr, uTime, uDrop, uSpread;
uniform float uW, uBeamX, uTop, uBottom, uLeft, uRight, uRadius, uStart, uScale;
uniform vec3 uEmber;

float hash(vec2 p){ p = fract(p*vec2(123.34,456.21)); p += dot(p, p+45.32); return fract(p.x*p.y); }
float noise(vec2 p){
  vec2 i = floor(p), f = fract(p);
  vec2 u = f*f*(3.0-2.0*f);
  return mix(mix(hash(i), hash(i+vec2(1.0,0.0)), u.x), mix(hash(i+vec2(0.0,1.0)), hash(i+vec2(1.0,1.0)), u.x), u.y);
}
float fbm(vec2 p){ float v = 0.0, a = 0.55; for (int i = 0; i < 4; i++){ v += a*noise(p); p = p*2.07 + 13.1; a *= 0.5; } return v; }

// Smoke around the shaft, lit from it and dim: widest near the frame, thinning toward the top. It leans away from the
// copy, and is ridged so it reads as wisps rather than one soft mass.
vec3 haze(vec2 p, float dx, float t, vec3 rose){
  vec2 q = vec2(p.x*0.0032, p.y*0.0026 - t*0.016);
  float smoke = fbm(q + fbm(q*1.7 + t*0.01));
  float lean = dx > 0.0 ? dx*0.65 : -dx*2.8;
  float lit = exp(-lean/((160.0 + 420.0*smoothstep(0.0, uTop, p.y))*uScale)) * (0.45 + 0.55*smoothstep(uTop*0.05, uTop*0.8, p.y));
  float ridge = 1.0 - abs(fbm(q*2.3 + 7.0) - 0.5)*2.0;
  float cloud = smoothstep(0.38, 0.92, smoke) * mix(0.35, 1.0, pow(ridge, 3.0)) * lit;
  float wisp = smoothstep(0.55, 0.9, smoke);
  return (mix(uEmber, rose, 0.4)*mix(0.3, 0.75, smoke) + vec3(1.0, 0.97, 0.93)*wisp*0.2)*cloud*0.9;
}

// Light pouring off a corner of the frame: off is how far out past its side, fall how far below the end of its rounded
// corner. Water leaving an edge falls on a parabola, so the sheet's reach out grows with the square root of how far it
// has dropped; the sheet and its spray grow in over the first pixels, so nothing starts in a line.
float spill(float off, float fall, float pour, float t){
  float drop = max(fall, 0.0);
  float lip = (7.0 + 8.0*sqrt(drop)) * mix(0.7, 1.0, uScale);
  float across = off/lip;
  float front = 1.0 - smoothstep(pour*640.0 - 120.0, pour*640.0, fall);
  float falling = step(0.0, fall) * front * exp(-fall/380.0) * (1.0 - smoothstep(uBottom - uTop - 140.0, uBottom - uTop, fall)) * pour;
  float streaks = noise(vec2(across*8.0, fall*0.011 - t*1.7)) * noise(vec2(across*19.0 + 4.0, fall*0.02 - t*2.3));
  float grow = smoothstep(0.0, 36.0, fall);
  float sheet = smoothstep(-0.02, 0.06, across) * (1.0 - smoothstep(0.85, 1.05, across)) * (0.45 + 1.9*streaks);
  float edge = exp(-pow((off - lip)/(2.6 + 0.05*drop), 2.0));
  float rim = exp(-abs(off)/2.4);
  float spray = exp(-max(off - lip, 0.0)/(30.0 + 0.14*drop)) * step(0.0, off) * 0.4;
  // The rim takes over from the outline's light over the 6px its crown fades out in, so the hand-off draws no seam.
  return ((sheet + spray)*grow + edge*1.4*smoothstep(0.0, 12.0, fall) + rim*1.1*smoothstep(0.0, 6.0, fall)) * falling;
}

void main(){
  vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y) / uDpr;
  // Drawn mirrored, so the nearer corner and the smoke's lean fall on the left, away from the copy.
  p.x = uW - p.x;
  float dx = p.x - uBeamX;
  float above = uTop - p.y;
  float t = uTime;
  vec3 white = vec3(1.0, 0.97, 0.93);
  vec3 rose = mix(uEmber, vec3(1.0, 0.42, 0.62), 0.45);
  vec3 c = vec3(0.0);

  // The shaft drops from the top of the page; uDrop is how far down it has reached (0 to 1 of the way to the frame).
  float reach = smoothstep(-40.0, 0.0, uDrop*(uTop + 40.0) - 40.0 - p.y) * smoothstep(uStart, uStart + 140.0, p.y);
  if (above > 0.0) {
    float near = 1.0/(1.0 + above*0.018);
    float flicker = 0.92 + 0.08*sin(t*7.3 + p.y*0.02) * sin(t*2.1);
    // Lengths of brighter and dimmer light slide down the shaft, so it streams like poured water.
    float stream = mix(1.0, 0.5 + 1.0*noise(vec2(dx*0.25, p.y*0.016 - t*2.6)), 0.6);
    // The shaft: a bright stream that flares into a white-hot tent over the last couple of hundred pixels, its sides
    // fringed in ember and traced with flow lines that curve out along the tent.
    float w = 2.4 + 3.2*near;
    float core = exp(-pow(dx/w, 2.0)) * flicker;
    float column = exp(-pow(dx/(w*4.0), 2.0)) * 0.42;
    float hw = 8.0 + 150.0*uScale/(1.0 + above/22.0);
    float ax = abs(dx);
    float tent = exp(-pow(ax/hw, 2.0)) * smoothstep(300.0, 0.0, above);
    float fringe = exp(-pow((ax - hw)/(hw*0.5 + 5.0), 2.0)) * smoothstep(360.0, 0.0, above);
    float lines = smoothstep(0.45, 0.85, noise(vec2(ax/hw*11.0, above*0.022 + t*1.8))) * exp(-pow((ax/hw - 1.1)/0.8, 2.0)) * smoothstep(380.0, 20.0, above);
    float halo = exp(-ax/(w*8.0 + 30.0)) * (0.45 + 0.45*near);
    // Sparks carried down the stream.
    vec2 fallAt = vec2(dx/4.0, (p.y - t*240.0)/16.0);
    float carried = step(0.9, hash(floor(fallAt))) * smoothstep(0.5, 0.0, length(fract(fallAt) - 0.5)) * exp(-pow(dx/(w*6.0 + 8.0), 2.0));
    float skirtW = 10.0 + 320.0*uScale*near*near;
    float skirt = exp(-pow(dx/skirtW, 2.0)) * near*near;
    float dots = step(length(fract(p/2.5) - 0.5), 0.18);
    // The skirt and the glow at its foot rest on the frame, so they thin out past its ends instead of stopping in a line.
    float onFrame = smoothstep(uLeft - 140.0, uLeft + 20.0, p.x) * (1.0 - smoothstep(uRight - 20.0, uRight + 140.0, p.x));
    skirt *= mix(0.35, 0.8, dots) * onFrame;
    float base = exp(-ax/(240.0*uScale)) * exp(-above/200.0) * onFrame;
    c += white*(core*1.4*stream + tent*1.3) + mix(uEmber, white, 0.55)*column*stream + mix(uEmber, white, 0.3)*halo*0.75*mix(1.0, stream, 0.5);
    c += mix(rose, white, 0.25)*fringe*1.3 + mix(rose, white, 0.5)*lines*0.9 + mix(white, rose, 0.3)*carried*0.9;
    c += uEmber*skirt*0.6;
    c += uEmber*base*0.35;
    // Glitter: sparse sparks in the flare, each twinkling on its own clock.
    vec2 cell = floor(p/6.0);
    float spark = step(0.965, hash(cell)) * exp(-pow(dx/(skirtW*0.9), 2.0)) * near;
    spark *= 0.5 + 0.5*sin(t*(2.0 + hash(cell + 3.1)*5.0) + hash(cell + 7.7)*40.0);
    spark *= smoothstep(0.35, 0.0, length(fract(p/6.0) - 0.5));
    c += mix(white, rose, 0.3)*spark*1.5;
    // Past the frame's ends nothing rests on it, so the flare thins out above its edge instead of stopping at it.
    float onTop = smoothstep(uLeft - 6.0, uLeft + 40.0, p.x) * (1.0 - smoothstep(uRight - 40.0, uRight + 6.0, p.x));
    c *= mix(smoothstep(0.0, 60.0, above), 1.0, onTop);
    c += haze(p, dx, t, rose);
    c *= reach;
  }
  // Beside the frame the smoke carries on below its top edge, thinning out, rather than stopping in a line.
  if (above <= 0.0) {
    float beside = 1.0 - smoothstep(uLeft - 40.0, uLeft, p.x) * (1.0 - smoothstep(uRight, uRight + 40.0, p.x));
    c += haze(p, dx, t, rose) * beside * exp(above/220.0) * uDrop;
  }

  // Where it lands: a film of light along the frame's top edge that streams away from the shaft, a bloom above it,
  // and at both corners a sheet that pours over the edge and falls away in streaks. uSpread grows from 0 once the shaft
  // arrives; each sheet starts falling when the film reaches its corner, the nearer one first.
  // The frame's outline across its top and round its corners, as a distance: a rounded box open at the bottom.
  float mid = (uLeft + uRight)*0.5;
  vec2 q = vec2(abs(p.x - mid) - ((uRight - uLeft)*0.5 - uRadius), uTop + uRadius - p.y);
  float outline = length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - uRadius;
  float crown = 1.0 - smoothstep(uTop + uRadius, uTop + uRadius + 6.0, p.y);
  float ends = exp(-(uRight - p.x)/160.0) + exp(-(p.x - uLeft)/160.0);
  float along = exp(-abs(dx)/(30.0 + 520.0*uSpread)) + 0.45*uSpread*ends;
  float film = 0.55 + 0.9*noise(vec2(abs(dx)*0.012 - t*1.1, above*0.35));
  float line = exp(-abs(outline)/1.7) * crown * along * mix(1.0, film, 0.5);
  // A skin of light rides the whole edge out to both corners ahead of their pours, so the water never thins out between.
  float runOut = 1.0 - smoothstep(-80.0, 0.0, abs(dx) - uSpread/0.85*max(uRight - uBeamX, uBeamX - uLeft));
  float skin = exp(-max(outline, 0.0)/4.0) * step(-1.5, outline) * crown * runOut * film;
  float soft = smoothstep(uLeft - 10.0, uLeft + 90.0, p.x) * (1.0 - smoothstep(uRight - 90.0, uRight + 10.0, p.x));
  float ripple = 0.8 + 0.4*noise(vec2(abs(dx)*0.006 - t*0.8, above*0.03));
  float bloom = exp(-max(above, 0.0)/(50.0*ripple)) * step(0.0, above) * soft * (exp(-abs(dx)/(80.0 + 300.0*uSpread)) + 0.25*ends) * uSpread * ripple;
  float bend = uRadius*0.29;
  float dR = length(p - vec2(uRight - bend, uTop + bend)), dL = length(p - vec2(uLeft + bend, uTop + bend));
  float corner = (exp(-dR/22.0) + 0.5*exp(-dR/80.0) + exp(-dL/22.0) + 0.5*exp(-dL/80.0)) * uSpread;
  float nearRight = step(uRight - uBeamX, uBeamX - uLeft);
  float first = smoothstep(0.45, 1.0, uSpread), second = smoothstep(0.75, 1.0, uSpread);
  float fall = p.y - uTop;
  float wet = spill(p.x - uRight, fall - uRadius, mix(second, first, nearRight), t) + spill(uLeft - p.x, fall - uRadius, mix(first, second, nearRight), t);
  vec3 water = mix(mix(uEmber, white, 0.75), mix(uEmber, rose, 0.35), smoothstep(0.0, 260.0, fall));

  c += mix(uEmber, white, 0.7)*line*1.4 + mix(uEmber, rose, 0.3)*bloom*0.9 + mix(uEmber, white, 0.45)*corner*0.8;
  c += mix(uEmber, white, 0.6)*skin*0.7 + mix(uEmber, rose, 0.3)*exp(-max(above, 0.0)/26.0)*step(0.0, above)*soft*runOut*ripple*0.22;
  c += water*wet;

  c += (hash(gl_FragCoord.xy + fract(t)*37.0) - 0.5) * 0.018;
  gl_FragColor = vec4(max(c, 0.0), 1.0);
}
`;

// Canvas pixels per CSS pixel. The light is soft, so three quarters of the screen's density looks the same and shades
// little over half the pixels.
export const beamScale = (devicePixelRatio: number) => Math.min(devicePixelRatio || 1, 1.5) * 0.75;

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
const easeOut = (t: number) => 1 - (1 - t) ** 3;
// Falling water speeds up: an eased-out shaft crept to a halt before its light spread, which read as a stall.
const fall = (t: number) => t * (0.4 + 0.6 * t);
export const DROP_SECONDS = 1.1;
export const SPREAD_SECONDS = 0.9;

// How far the shaft has fallen and its light has run along the frame, at a time since it started.
export function arrival(seconds: number) {
	return { drop: fall(clamp01(seconds / DROP_SECONDS)), spread: easeOut(clamp01((seconds - DROP_SECONDS * 0.95) / SPREAD_SECONDS)) };
}

// The ember as the page resolves it: the canvas's own color is var(--brand).
function emberRGB(canvas: HTMLCanvasElement): [number, number, number] {
	const probe = document.createElement('canvas').getContext('2d')!;
	probe.fillStyle = getComputedStyle(canvas).color;
	probe.fillRect(0, 0, 1, 1);
	const [r, g, b] = probe.getImageData(0, 0, 1, 1).data;
	return [r / 255, g / 255, b / 255];
}

// at: where along the frame the shaft lands, from its left edge (0 to 1); start: how far down the page it begins, in CSS px.
export function startBeam(canvas: HTMLCanvasElement, frame: HTMLElement, { at = 0.31, start = -200 } = {}): (() => void) | null {
	const gl = canvas.getContext('webgl', { antialias: false, alpha: false, powerPreference: 'high-performance' });
	if (!gl) return null;
	const program = gl.createProgram()!;
	for (const [type, source] of [
		[gl.VERTEX_SHADER, 'attribute vec2 aPos; void main(){ gl_Position = vec4(aPos, 0.0, 1.0); }'],
		[gl.FRAGMENT_SHADER, FRAG],
	] as const) {
		const shader = gl.createShader(type)!;
		gl.shaderSource(shader, source);
		gl.compileShader(shader);
		gl.attachShader(program, shader);
	}
	gl.linkProgram(program);
	if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program) ?? 'beam: link failed');
	gl.useProgram(program);
	const buffer = gl.createBuffer();
	gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
	gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
	const position = gl.getAttribLocation(program, 'aPos');
	gl.enableVertexAttribArray(position);
	gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 0, 0);
	const u = (name: string) => gl.getUniformLocation(program, name);
	gl.uniform3fv(u('uEmber'), emberRGB(canvas));

	let dpr = 1;
	const place = () => {
		const box = canvas.getBoundingClientRect();
		const f = frame.getBoundingClientRect();
		dpr = beamScale(window.devicePixelRatio);
		canvas.width = Math.max(1, Math.round(box.width * dpr));
		canvas.height = Math.max(1, Math.round(box.height * dpr));
		gl.viewport(0, 0, canvas.width, canvas.height);
		gl.uniform2f(u('uRes'), canvas.width, canvas.height);
		gl.uniform1f(u('uDpr'), dpr);
		// The shader works mirrored, so the frame's edges swap and at counts from its right edge.
		gl.uniform1f(u('uW'), box.width);
		gl.uniform1f(u('uTop'), f.top - box.top);
		gl.uniform1f(u('uBottom'), f.bottom - box.top);
		gl.uniform1f(u('uLeft'), box.right - f.right);
		gl.uniform1f(u('uRight'), box.right - f.left);
		gl.uniform1f(u('uBeamX'), box.right - f.left - f.width * at);
		gl.uniform1f(u('uRadius'), parseFloat(getComputedStyle(frame).borderTopLeftRadius) || 0);
		gl.uniform1f(u('uStart'), start);
		// A narrow screen gets a narrower flare and cloud, so they stay clear of the copy.
		gl.uniform1f(u('uScale'), Math.min(1, Math.max(0.45, box.width / 1200)));
	};

	let frameId = 0;
	let running = false;
	let visible = true;
	let started = -1;
	const t0 = performance.now();
	const tick = (now: number) => {
		const t = (now - t0) / 1000;
		if (started < 0) started = t;
		const { drop, spread } = arrival(t - started);
		gl.uniform1f(u('uTime'), t);
		gl.uniform1f(u('uDrop'), drop);
		gl.uniform1f(u('uSpread'), spread);
		gl.drawArrays(gl.TRIANGLES, 0, 3);
		if (!canvas.dataset.ready) canvas.dataset.ready = '';
		frameId = requestAnimationFrame(tick);
	};
	const sync = () => {
		const run = visible && !document.hidden;
		if (run === running) return;
		running = run;
		if (run) frameId = requestAnimationFrame(tick);
		else cancelAnimationFrame(frameId);
	};

	place();
	const resizer = new ResizeObserver(place);
	resizer.observe(canvas);
	resizer.observe(frame);
	const watcher = new IntersectionObserver(([entry]) => {
		visible = entry.isIntersecting;
		sync();
	});
	watcher.observe(canvas);
	document.addEventListener('visibilitychange', sync);
	const stop = () => {
		// The CSS beam stands in only while the canvas is not marked as drawn.
		delete canvas.dataset.ready;
		cancelAnimationFrame(frameId);
		running = false;
		resizer.disconnect();
		watcher.disconnect();
		document.removeEventListener('visibilitychange', sync);
	};
	canvas.addEventListener('webglcontextlost', stop);
	sync();
	return stop;
}
