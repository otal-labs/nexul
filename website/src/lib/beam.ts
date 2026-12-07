// The home hero's beam: a shaft of light that falls onto the board's frame, flares into a dotted skirt just above it,
// and runs along the frame's top edge and down its right side, in smoky ember haze. One fragment shader, plain WebGL;
// the canvas is screen-blended over the hero, so it only ever adds light.

const FRAG = `
precision highp float;
uniform vec2 uRes;
uniform float uDpr, uTime, uDrop, uSpread;
uniform float uBeamX, uTop, uBottom, uLeft, uRight, uStart, uScale;
uniform vec3 uEmber;

float hash(vec2 p){ p = fract(p*vec2(123.34,456.21)); p += dot(p, p+45.32); return fract(p.x*p.y); }
float noise(vec2 p){
  vec2 i = floor(p), f = fract(p);
  vec2 u = f*f*(3.0-2.0*f);
  return mix(mix(hash(i), hash(i+vec2(1.0,0.0)), u.x), mix(hash(i+vec2(0.0,1.0)), hash(i+vec2(1.0,1.0)), u.x), u.y);
}
float fbm(vec2 p){ float v = 0.0, a = 0.55; for (int i = 0; i < 4; i++){ v += a*noise(p); p = p*2.07 + 13.1; a *= 0.5; } return v; }

void main(){
  vec2 p = vec2(gl_FragCoord.x, uRes.y - gl_FragCoord.y) / uDpr;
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
    // The shaft: a hairline far up that flares into a white-hot tent over the last couple of hundred pixels,
    // its sides fringed in ember.
    float w = 1.3 + 2.4*near;
    float core = exp(-pow(dx/w, 2.0)) * flicker;
    float column = exp(-pow(dx/(w*3.0), 2.0)) * 0.28;
    float hw = 5.0 + 105.0*uScale/(1.0 + above/18.0);
    float ax = abs(dx);
    float tent = exp(-pow(ax/hw, 2.0)) * smoothstep(260.0, 0.0, above);
    float fringe = exp(-pow((ax - hw)/(hw*0.45 + 4.0), 2.0)) * smoothstep(320.0, 0.0, above);
    float halo = exp(-ax/(w*6.0 + 18.0)) * (0.3 + 0.4*near);
    float skirtW = 10.0 + 320.0*uScale*near*near;
    float skirt = exp(-pow(dx/skirtW, 2.0)) * near*near;
    float dots = step(length(fract(p/2.5) - 0.5), 0.18);
    skirt *= mix(0.35, 0.8, dots);
    // Smoke around the shaft, lit from it and dim: widest near the frame, thinning toward the top.
    vec2 q = vec2(p.x*0.0032, p.y*0.0026 - t*0.016);
    float smoke = fbm(q + fbm(q*1.7 + t*0.01));
    // The cloud leans away from the copy, toward the frame's right side.
    float lean = dx > 0.0 ? dx*0.65 : -dx*2.8;
    float lit = exp(-lean/((160.0 + 420.0*smoothstep(0.0, uTop, p.y))*uScale)) * (0.45 + 0.55*smoothstep(uTop*0.05, uTop*0.8, p.y));
    // Ridged, so the smoke reads as wisps rather than one soft mass.
    float ridge = 1.0 - abs(fbm(q*2.3 + 7.0) - 0.5)*2.0;
    float cloud = smoothstep(0.38, 0.92, smoke) * mix(0.35, 1.0, pow(ridge, 3.0)) * lit;
    float base = exp(-ax/(240.0*uScale)) * exp(-above/200.0);
    c += white*(core*1.3 + tent*1.25) + mix(uEmber, white, 0.55)*column + mix(uEmber, white, 0.3)*halo*0.55;
    c += mix(rose, white, 0.25)*fringe*1.2;
    c += uEmber*skirt*0.6;
    float wisp = smoothstep(0.55, 0.9, smoke);
    c += (mix(uEmber, rose, 0.4)*mix(0.3, 0.75, smoke) + white*wisp*0.2)*cloud*0.9;
    c += uEmber*base*0.35;
    // Glitter: sparse sparks in the flare, each twinkling on its own clock.
    vec2 cell = floor(p/6.0);
    float spark = step(0.965, hash(cell)) * exp(-pow(dx/(skirtW*0.9), 2.0)) * near;
    spark *= 0.5 + 0.5*sin(t*(2.0 + hash(cell + 3.1)*5.0) + hash(cell + 7.7)*40.0);
    spark *= smoothstep(0.35, 0.0, length(fract(p/6.0) - 0.5));
    c += mix(white, rose, 0.3)*spark*1.5;
    c *= reach;
  }

  // Where it lands: a bright line along the frame's top edge that fades away from the shaft, a bloom above it,
  // and a rim down the right side. uSpread grows from 0 once the shaft arrives.
  float inside = smoothstep(uLeft - 2.0, uLeft + 40.0, p.x) * (1.0 - smoothstep(uRight - 1.0, uRight + 1.0, p.x));
  float along = exp(-abs(dx)/(30.0 + 520.0*uSpread)) + 0.35*uSpread*exp(-(uRight - p.x)/140.0);
  float line = exp(-abs(p.y - uTop)/1.1) * inside * along;
  float soft = smoothstep(uLeft - 2.0, uLeft + 60.0, p.x) * (1.0 - smoothstep(uRight - 30.0, uRight + 40.0, p.x));
  float bloom = exp(-max(above, 0.0)/60.0) * step(0.0, above) * soft * (exp(-abs(dx)/(80.0 + 300.0*uSpread)) + 0.35*exp(-(uRight - p.x)/160.0)) * uSpread;
  float rimX = exp(-abs(p.x - uRight)/1.8) + 0.35*exp(-abs(p.x - uRight)/14.0);
  float rim = rimX * step(uTop, p.y) * (1.0 - smoothstep(uBottom - 80.0, uBottom, p.y)) * exp(-(p.y - uTop)/300.0) * uSpread;
  float corner = (exp(-length(p - vec2(uRight, uTop))/26.0) + 0.5*exp(-length(p - vec2(uRight, uTop))/90.0)) * uSpread;
  float outside = smoothstep(uTop - 30.0, uTop + 30.0, p.y) * (1.0 - smoothstep(uBottom - 120.0, uBottom, p.y)) * smoothstep(uRight - 24.0, uRight + 24.0, p.x) * exp(-(p.x - uRight)/46.0) * exp(-max(p.y - uTop, 0.0)/420.0) * uSpread;
  c += uEmber*outside*0.55;
  c += mix(uEmber, white, 0.7)*line*1.4 + mix(uEmber, rose, 0.3)*bloom*0.9 + mix(uEmber, white, 0.45)*(rim*1.5 + corner*0.8);

  c += (hash(gl_FragCoord.xy + fract(t)*37.0) - 0.5) * 0.018;
  gl_FragColor = vec4(max(c, 0.0), 1.0);
}
`;

const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
const easeOut = (t: number) => 1 - (1 - t) ** 3;
export const DROP_SECONDS = 1.1;
export const SPREAD_SECONDS = 0.9;

// How far the shaft has fallen and its light has run along the frame, at a time since it started.
export function arrival(seconds: number) {
	return { drop: easeOut(clamp01(seconds / DROP_SECONDS)), spread: easeOut(clamp01((seconds - DROP_SECONDS * 0.8) / SPREAD_SECONDS)) };
}

// The ember as the page resolves it: the canvas's own color is var(--brand).
function emberRGB(canvas: HTMLCanvasElement): [number, number, number] {
	const probe = document.createElement('canvas').getContext('2d')!;
	probe.fillStyle = getComputedStyle(canvas).color;
	probe.fillRect(0, 0, 1, 1);
	const [r, g, b] = probe.getImageData(0, 0, 1, 1).data;
	return [r / 255, g / 255, b / 255];
}

// at: where along the frame the shaft lands (0 to 1); start: how far down the page it begins, in CSS px.
export function startBeam(canvas: HTMLCanvasElement, frame: HTMLElement, { at = 0.69, start = -200 } = {}): (() => void) | null {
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
		dpr = Math.min(window.devicePixelRatio || 1, 1.5);
		canvas.width = Math.max(1, Math.round(box.width * dpr));
		canvas.height = Math.max(1, Math.round(box.height * dpr));
		gl.viewport(0, 0, canvas.width, canvas.height);
		gl.uniform2f(u('uRes'), canvas.width, canvas.height);
		gl.uniform1f(u('uDpr'), dpr);
		gl.uniform1f(u('uTop'), f.top - box.top);
		gl.uniform1f(u('uBottom'), f.bottom - box.top);
		gl.uniform1f(u('uLeft'), f.left - box.left);
		gl.uniform1f(u('uRight'), f.right - box.left);
		gl.uniform1f(u('uBeamX'), f.left - box.left + f.width * at);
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
