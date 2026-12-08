// Smoke behind the home hero: a small fluid simulation. Moving the pointer over the hero drops ember into it and
// stirs it; the smoke swirls, spreads and fades. The loop runs only while there is smoke to move and stops a few
// seconds after the pointer goes still.

const SIM = 128; // velocity grid, short side
const DYE = 256; // colour grid, short side

const BASE = `#version 300 es
precision highp float;
uniform vec2 texel;
out vec2 vUv; out vec2 vL; out vec2 vR; out vec2 vT; out vec2 vB;
void main(){
	vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
	vUv = p;
	vL = p - vec2(texel.x, 0.0); vR = p + vec2(texel.x, 0.0);
	vT = p + vec2(0.0, texel.y); vB = p - vec2(0.0, texel.y);
	gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;
const head = `#version 300 es
precision highp float;
in vec2 vUv; in vec2 vL; in vec2 vR; in vec2 vT; in vec2 vB;
out vec4 o;
`;
const FS = {
	splat: head + `uniform sampler2D target; uniform float aspect; uniform vec3 color; uniform vec2 point; uniform float radius;
void main(){ vec2 p = vUv - point; p.x *= aspect; o = vec4(texture(target, vUv).xyz + exp(-dot(p, p) / radius) * color, 1.0); }`,
	advect: head + `uniform sampler2D velocity; uniform sampler2D source; uniform vec2 vtexel; uniform float dt; uniform float fade;
void main(){ vec2 c = vUv - dt * texture(velocity, vUv).xy * vtexel; o = texture(source, c) / (1.0 + fade * dt); }`,
	divergence: head + `uniform sampler2D velocity;
void main(){
	float L = texture(velocity, vL).x, R = texture(velocity, vR).x, T = texture(velocity, vT).y, B = texture(velocity, vB).y;
	vec2 C = texture(velocity, vUv).xy;
	if (vL.x < 0.0) L = -C.x; if (vR.x > 1.0) R = -C.x; if (vT.y > 1.0) T = -C.y; if (vB.y < 0.0) B = -C.y;
	o = vec4(0.5 * (R - L + T - B), 0.0, 0.0, 1.0);
}`,
	curl: head + `uniform sampler2D velocity;
void main(){ o = vec4(0.5 * (texture(velocity, vR).y - texture(velocity, vL).y - texture(velocity, vT).x + texture(velocity, vB).x), 0.0, 0.0, 1.0); }`,
	vorticity: head + `uniform sampler2D velocity; uniform sampler2D curl; uniform float strength; uniform float dt;
void main(){
	float L = texture(curl, vL).x, R = texture(curl, vR).x, T = texture(curl, vT).x, B = texture(curl, vB).x, C = texture(curl, vUv).x;
	vec2 f = 0.5 * vec2(abs(T) - abs(B), abs(R) - abs(L));
	f /= length(f) + 0.0001; f *= strength * C; f.y *= -1.0;
	o = vec4(clamp(texture(velocity, vUv).xy + f * dt, -1000.0, 1000.0), 0.0, 1.0);
}`,
	pressure: head + `uniform sampler2D pressure; uniform sampler2D divergence;
void main(){
	float L = texture(pressure, vL).x, R = texture(pressure, vR).x, T = texture(pressure, vT).x, B = texture(pressure, vB).x;
	o = vec4((L + R + B + T - texture(divergence, vUv).x) * 0.25, 0.0, 0.0, 1.0);
}`,
	gradient: head + `uniform sampler2D pressure; uniform sampler2D velocity;
void main(){
	float L = texture(pressure, vL).x, R = texture(pressure, vR).x, T = texture(pressure, vT).x, B = texture(pressure, vB).x;
	o = vec4(texture(velocity, vUv).xy - vec2(R - L, T - B), 0.0, 1.0);
}`,
	scale: head + `uniform sampler2D source; uniform float value;
void main(){ o = value * texture(source, vUv); }`,
	// The smoke as light: soft-clipped so dense smoke never turns white, alpha from its brightness.
	display: head + `uniform sampler2D source;
void main(){ vec3 c = texture(source, vUv).rgb; c = c / (1.0 + c); float a = max(c.r, max(c.g, c.b)); o = vec4(c, a); }`,
};

/** Compiles and links a program; throws with the driver's log so a broken shader shows in the console. */
function program(gl: WebGL2RenderingContext, frag: string, vert: string) {
	const p = gl.createProgram()!;
	for (const [type, src] of [[gl.VERTEX_SHADER, vert], [gl.FRAGMENT_SHADER, frag]] as const) {
		const s = gl.createShader(type)!;
		gl.shaderSource(s, src);
		gl.compileShader(s);
		if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s) ?? 'shader');
		gl.attachShader(p, s);
		gl.deleteShader(s);
	}
	gl.linkProgram(p);
	if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p) ?? 'link');
	return p;
}

/** Every active uniform's location, looked up once. */
function uniforms(gl: WebGL2RenderingContext, p: WebGLProgram) {
	const out: Record<string, WebGLUniformLocation | null> = {};
	const n = gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS) as number;
	for (let i = 0; i < n; i++) {
		const name = gl.getActiveUniform(p, i)!.name.replace(/\[0\]$/, '');
		out[name] = gl.getUniformLocation(p, name);
	}
	return out;
}

// Canvas pixels per CSS pixel: the smoke is a blur, so half the screen's density looks the same at a quarter of the pixels.
export const smokeScale = (devicePixelRatio: number) => Math.min(devicePixelRatio || 1, 1.5) * 0.5;

type Fbo = { tex: WebGLTexture; fb: WebGLFramebuffer; w: number; h: number };
type Pair = { read: Fbo; write: Fbo; swap(): void };

export function mountSmoke(box: HTMLElement, canvas: HTMLCanvasElement) {
	const gl = canvas.getContext('webgl2', { alpha: true, premultipliedAlpha: true, antialias: false, depth: false, stencil: false });
	if (!gl || !gl.getExtension('EXT_color_buffer_float')) return;

	const progs = Object.fromEntries(
		Object.entries(FS).map(([name, src]) => {
			const p = program(gl, src, BASE);
			return [name, { p, uni: uniforms(gl, p) }];
		}),
	) as Record<keyof typeof FS, { p: WebGLProgram; uni: ReturnType<typeof uniforms> }>;

	const fbo = (w: number, h: number): Fbo => {
		const tex = gl.createTexture()!;
		gl.bindTexture(gl.TEXTURE_2D, tex);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
		gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, w, h, 0, gl.RGBA, gl.HALF_FLOAT, null);
		const fb = gl.createFramebuffer()!;
		gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
		gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0);
		gl.clearColor(0, 0, 0, 0);
		gl.clear(gl.COLOR_BUFFER_BIT);
		return { tex, fb, w, h };
	};
	const pair = (w: number, h: number): Pair => {
		const p = { read: fbo(w, h), write: fbo(w, h), swap() { [p.read, p.write] = [p.write, p.read]; } };
		return p;
	};
	const free = (f: Fbo) => (gl.deleteTexture(f.tex), gl.deleteFramebuffer(f.fb));

	let aspect = 1, vel!: Pair, dye!: Pair, prs!: Pair, div!: Fbo, crl!: Fbo;
	const size = (short: number) => (aspect >= 1 ? [Math.round(short * aspect), short] : [short, Math.round(short / aspect)]);
	const resize = () => {
		const dpr = smokeScale(devicePixelRatio);
		canvas.width = Math.max(1, Math.round(box.clientWidth * dpr));
		canvas.height = Math.max(1, Math.round(box.clientHeight * dpr));
		aspect = canvas.width / canvas.height;
		[vel, dye, prs].forEach((p) => p && (free(p.read), free(p.write)));
		[div, crl].forEach((f) => f && free(f));
		const [sw, sh] = size(SIM), [dw, dh] = size(DYE);
		vel = pair(sw, sh);
		dye = pair(dw, dh);
		prs = pair(sw, sh);
		div = fbo(sw, sh);
		crl = fbo(sw, sh);
	};
	resize();

	// One pass: bind a program, its textures in order, draw into a target (or the screen).
	const pass = (name: keyof typeof FS, target: Fbo | null, set: (u: Record<string, WebGLUniformLocation | null>) => void, tex: Record<string, WebGLTexture> = {}) => {
		const { p, uni } = progs[name];
		gl.useProgram(p);
		const w = target ? target.w : canvas.width, h = target ? target.h : canvas.height;
		gl.uniform2f(uni.texel, 1 / w, 1 / h);
		Object.entries(tex).forEach(([n, t], i) => {
			gl.activeTexture(gl.TEXTURE0 + i);
			gl.bindTexture(gl.TEXTURE_2D, t);
			gl.uniform1i(uni[n], i);
		});
		set(uni);
		gl.bindFramebuffer(gl.FRAMEBUFFER, target ? target.fb : null);
		gl.viewport(0, 0, w, h);
		gl.drawArrays(gl.TRIANGLES, 0, 3);
	};

	const splat = (x: number, y: number, dx: number, dy: number, color: number[]) => {
		pass('splat', vel.write, (u) => {
			gl.uniform1f(u.aspect, aspect);
			gl.uniform2f(u.point, x, y);
			gl.uniform3f(u.color, dx, dy, 0);
			gl.uniform1f(u.radius, 0.0022 * Math.max(1, aspect) * 0.6);
		}, { target: vel.read.tex });
		vel.swap();
		pass('splat', dye.write, (u) => {
			gl.uniform1f(u.aspect, aspect);
			gl.uniform2f(u.point, x, y);
			gl.uniform3f(u.color, color[0], color[1], color[2]);
			gl.uniform1f(u.radius, 0.0024 * Math.max(1, aspect) * 0.6);
		}, { target: dye.read.tex });
		dye.swap();
	};

	const step = (dt: number) => {
		pass('curl', crl, () => {}, { velocity: vel.read.tex });
		pass('vorticity', vel.write, (u) => (gl.uniform1f(u.strength, 22), gl.uniform1f(u.dt, dt)), { velocity: vel.read.tex, curl: crl.tex });
		vel.swap();
		pass('divergence', div, () => {}, { velocity: vel.read.tex });
		pass('scale', prs.write, (u) => gl.uniform1f(u.value, 0.8), { source: prs.read.tex });
		prs.swap();
		for (let i = 0; i < 16; i++) {
			pass('pressure', prs.write, () => {}, { pressure: prs.read.tex, divergence: div.tex });
			prs.swap();
		}
		pass('gradient', vel.write, () => {}, { pressure: prs.read.tex, velocity: vel.read.tex });
		vel.swap();
		pass('advect', vel.write, (u) => (gl.uniform2f(u.vtexel, 1 / vel.read.w, 1 / vel.read.h), gl.uniform1f(u.dt, dt), gl.uniform1f(u.fade, 0.25)), { velocity: vel.read.tex, source: vel.read.tex });
		vel.swap();
		pass('advect', dye.write, (u) => (gl.uniform2f(u.vtexel, 1 / vel.read.w, 1 / vel.read.h), gl.uniform1f(u.dt, dt), gl.uniform1f(u.fade, 1.0)), { velocity: vel.read.tex, source: dye.read.tex });
		dye.swap();
	};

	// Ember and a deeper red, the smoke turning slowly between them.
	const EMBER = [0.98, 0.4, 0.24], DEEP = [0.72, 0.14, 0.1];
	const smokeAt = (t: number) => {
		const k = 0.5 + 0.5 * Math.sin(t * 0.0011);
		return EMBER.map((e, i) => (e + (DEEP[i] - e) * k) * 0.1);
	};

	let raf = 0, last = 0, lastInput = 0, prev: { x: number; y: number } | null = null;
	const queue: [number, number, number, number][] = [];
	const frame = (now: number) => {
		const dt = Math.min(0.033, (now - last) / 1000 || 0.016);
		last = now;
		while (queue.length) {
			const [x, y, dx, dy] = queue.shift()!;
			splat(x, y, dx, dy, smokeAt(now));
		}
		step(dt);
		gl.clearColor(0, 0, 0, 0);
		pass('display', null, () => {}, { source: dye.read.tex });
		// Six seconds after the last stir the smoke has faded to nothing: stop until the next.
		if (now - lastInput > 6000) {
			gl.bindFramebuffer(gl.FRAMEBUFFER, null);
			gl.clear(gl.COLOR_BUFFER_BIT);
			raf = 0;
			return;
		}
		raf = requestAnimationFrame(frame);
	};

	window.addEventListener(
		'pointermove',
		(e) => {
			const r = box.getBoundingClientRect();
			if (e.clientY < r.top || e.clientY > r.bottom) return void (prev = null);
			const x = (e.clientX - r.left) / r.width, y = 1 - (e.clientY - r.top) / r.height;
			if (prev) {
				const dx = (x - prev.x) * 5000, dy = (y - prev.y) * 5000;
				if (Math.abs(dx) + Math.abs(dy) > 2 && queue.length < 8) queue.push([x, y, dx, dy]);
			}
			prev = { x, y };
			lastInput = performance.now();
			if (!raf) {
				last = performance.now();
				raf = requestAnimationFrame(frame);
			}
		},
		{ passive: true },
	);
	// Reallocating clears the smoke, so only a real change of size does it (the observer also fires once on observe()).
	new ResizeObserver(() => {
		const dpr = smokeScale(devicePixelRatio);
		if (Math.max(1, Math.round(box.clientWidth * dpr)) === canvas.width && Math.max(1, Math.round(box.clientHeight * dpr)) === canvas.height) return;
		resize();
	}).observe(box);
}
