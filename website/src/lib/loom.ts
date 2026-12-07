// The home hero's loom: bundles of fine strands curving into one bright core over a drifting field, drawn with plain
// WebGL so the page ships no 3D library. A few strands carry labels of real work into the core.

const BG_LIB = `
precision highp float;
varying vec2 vUv;
uniform float uTime;
uniform vec2 uRes;
uniform float uWarp;
uniform float uGrain;
float hash21(vec2 p){ p = fract(p*vec2(123.34,456.21)); p += dot(p, p+45.32); return fract(p.x*p.y); }
float vnoise(vec2 p){
  vec2 i = floor(p), f = fract(p);
  vec2 u = f*f*(3.0-2.0*f);
  float a = hash21(i), b = hash21(i+vec2(1.0,0.0));
  float c = hash21(i+vec2(0.0,1.0)), d = hash21(i+vec2(1.0,1.0));
  return mix(mix(a,b,u.x), mix(c,d,u.x), u.y);
}
float fbm3(vec2 p){ float v=0.0,a=0.58; for(int i=0;i<3;i++){ v+=a*vnoise(p); p=p*2.03+11.7; a*=0.5; } return v; }
float fbm4(vec2 p){ float v=0.0,a=0.58; for(int i=0;i<4;i++){ v+=a*vnoise(p); p=p*2.03+11.7; a*=0.5; } return v; }
vec3 blob(vec2 p, vec2 c, vec2 r, float k, vec3 col){ vec2 d = (p-c)/r; return col * exp(-pow(max(dot(d,d),1e-8), k)); }
vec2 drift(vec2 p, float t){
  vec2 s = vec2(fbm3(p*1.15 + vec2(t*0.031, -t*0.024)), fbm3(p*1.32 + vec2(-t*0.027, t*0.036) + 19.1)) - 0.5;
  vec2 q = p + s * uWarp * 1.35;
  float n1 = fbm4(q*2.35 + vec2( t*0.105,  t*0.072));
  float n2 = fbm4(q*1.95 + vec2(-t*0.088,  t*0.096) + 5.3);
  return p + (vec2(n1,n2) - 0.5) * uWarp * 2.1;
}
vec3 addGrain(vec3 c, vec2 fc, float t){
  float lum   = dot(c, vec3(0.299,0.587,0.114));
  float veil  = fbm4(fc*0.0055 + vec2(t*0.115, -t*0.086)) - 0.5;
  float ridge = abs(fbm4(fc*0.017 + vec2(-t*0.15, t*0.11)) - 0.5) * 2.0 - 0.5;
  float fine  = fbm4(fc*0.062  + vec2(-t*0.42, t*0.33))   - 0.5;
  float dith  = hash21(fc + fract(t*0.83)*vec2(37.0,17.0)) - 0.5;
  c += veil  * uGrain * (0.45 + 2.4*lum);
  c += ridge * uGrain * 0.55 * (0.10 + 1.3*lum);
  c += fine  * uGrain * 0.50 * (0.15 + lum);
  c += dith  * 0.012;
  return c;
}
`;

// The field: a deep blue mass low on the left and a brighter one off the right edge, both drifting.
const FIELD = `
void main(){
  vec2 p = vec2(vUv.x, 1.0 - vUv.y);
  vec2 q = drift(p, uTime);
  vec3 c = vec3(0.0196,0.0431,0.1020);
  c += blob(q + vec2(sin(uTime*0.085+0.00), cos(uTime*0.071+0.00))*0.020, vec2(0.0887,0.9976), vec2(0.2789,0.2188), 1.1419, vec3(0.5000,0.6600,1.0000));
  c += blob(q + vec2(sin(uTime*0.113+1.73), cos(uTime*0.094+1.73))*0.029, vec2(-0.4378,0.6843), vec2(0.6606,0.1894), 2.9997, vec3(0.0300,0.0550,0.1300));
  c += blob(q + vec2(sin(uTime*0.141+3.46), cos(uTime*0.117+3.46))*0.038, vec2(0.9455,1.1276), vec2(0.4270,0.3598), 3.0000, vec3(0.0550,0.1500,0.5000));
  c += blob(q + vec2(sin(uTime*0.169+5.19), cos(uTime*0.140+5.19))*0.020, vec2(0.9568,0.0913), vec2(0.4705,0.3581), 3.0000, vec3(0.0280,0.0550,0.1450));
  c += blob(q + vec2(sin(uTime*0.085+0.64), cos(uTime*0.071+0.64))*0.029, vec2(0.2259,0.8554), vec2(0.1418,0.2276), 1.2952, vec3(0.1100,0.2500,0.7000));
  c += blob(q + vec2(sin(uTime*0.113+2.37), cos(uTime*0.094+2.37))*0.038, vec2(-0.1385,0.5331), vec2(0.3422,0.3978), 2.8585, vec3(0.0650,0.1750,0.5450));
  c += blob(q + vec2(sin(uTime*0.141+4.10), cos(uTime*0.117+4.10))*0.020, vec2(0.9897,-0.0326), vec2(0.3379,0.3125), 2.2654, vec3(0.0400,0.0750,0.1850));
  c += blob(q + vec2(sin(uTime*0.169+5.83), cos(uTime*0.140+5.83))*0.029, vec2(1.9667,-0.0082), vec2(0.8829,0.2995), 2.9998, vec3(0.2400,0.5000,1.3500));
  c += blob(q + vec2(sin(uTime*0.085+1.27), cos(uTime*0.071+1.27))*0.038, vec2(0.0303,0.9836), vec2(0.1342,0.1554), 1.1669, vec3(0.2200,0.4000,0.9500));
  c += blob(q + vec2(sin(uTime*0.113+3.00), cos(uTime*0.094+3.00))*0.020, vec2(0.4472,0.9547), vec2(0.1672,0.1445), 1.1067, vec3(0.0950,0.2350,0.6400));
  c = mix(c, 1.0 - exp(-c * 1.16), smoothstep(0.40, 1.05, max(max(c.r, c.g), c.b)));
  c = addGrain(c, gl_FragCoord.xy, uTime);
  gl_FragColor = vec4(max(c, 0.0), 1.0);
}
`;

const STRAND_VERT = `
attribute vec3 position, aNext, aInfo, aSway, aCol;
attribute float aSide, aWidth, aInt, aCore, aSeed;
uniform mat4 uProj, uView;
uniform float uTime, uIntro; uniform vec2 uRes;
varying float vT, vR, vEdge, vInt, vCore, vSeed, vCov, vHalf;
varying vec3 vCol;
vec3 wobble(vec3 b, float t, float ph, float wb){
  float w  = sin(uTime*0.46 + ph + t*3.2) * wb * pow(t,1.35) * 1.7;
  float w2 = sin(uTime*0.27 + ph*2.3 + t*1.8) * wb * pow(t,1.6) * 2.2;
  vec3 q = b + aSway * w;
  q += normalize(cross(aSway, normalize(b + 1e-5))) * w2;
  return q * mix(0.30, 1.0, uIntro);
}
void main(){
  float t = aInfo.x, ph = aInfo.y, wb = aInfo.z;
  vec3 p  = wobble(position, t, ph, wb);
  vec3 pn = wobble(aNext, t, ph, wb);
  vec4 cur = uProj * uView * vec4(p, 1.0);
  vec4 nex = uProj * uView * vec4(pn, 1.0);
  vec2 a = cur.xy / max(cur.w, 1e-4) * uRes;
  vec2 b = nex.xy / max(nex.w, 1e-4) * uRes;
  vec2 dir = normalize(b - a + vec2(1e-5));
  vec2 nrm = vec2(-dir.y, dir.x);
  vR = length(p);
  float hw = aWidth * (0.66 + 0.34 * exp(-vR * 1.40)) * 0.5;
  float halfE = max(hw, 0.50);
  float halfG = halfE + 0.5;
  vCov = hw / halfE; vHalf = halfE;
  cur.xy += nrm * sign(aSide) * halfG / (uRes * 0.5) * cur.w;
  vEdge = sign(aSide) * (halfG / halfE);
  vT = t; vInt = aInt * uIntro; vCore = aCore; vSeed = aSeed; vCol = aCol;
  gl_Position = cur;
}
`;

const STRAND_FRAG = `
precision highp float;
varying float vT, vR, vEdge, vInt, vCore, vSeed, vCov, vHalf;
varying vec3 vCol;
uniform float uTime;
void main(){
  float e = clamp(1.0 - abs(vEdge), 0.0, 1.0);
  float halo = pow(e, 3.0), wisp = pow(e, 0.60);
  float dpx = abs(vEdge) * vHalf;
  float coreW = max(vHalf * 0.20, 0.55);
  float core = clamp(coreW - dpx + 0.5, 0.0, 1.0);
  float tw = 0.76 + 0.24 * (0.5 + 0.5 * sin(uTime*(0.8 + vSeed*0.6) + vSeed*40.0));
  float rad = 0.095 + 0.62 * exp(-vR * 1.35);
  rad *= smoothstep(0.022, 0.108, vR);
  rad *= 1.0 - smoothstep(0.50, 1.0, vT);
  float I = vInt * rad * tw * vCov * 1.32;
  vec3 c = min(vCol*halo*1.30 + vCol*wisp*0.38 + vec3(0.86,0.98,1.0)*core*vCore, vec3(12.0));
  float a = (wisp*0.15 + halo*0.46 + core*vCore*0.42) * I;
  gl_FragColor = vec4(c * I, clamp(a, 0.0, 1.0));
}
`;

const STAR_VERT = `
attribute vec3 position; attribute float aS;
uniform mat4 uProj, uView; uniform float uTime, uPx;
varying float vA; varying float vS;
void main(){
  gl_Position = uProj * uView * vec4(position, 1.0);
  gl_PointSize = max(aS*1.5, 1.0) * uPx;
  float tw = 0.5 + 0.5*sin(uTime*(0.7 + aS*0.9) + aS*57.0);
  vA = (0.16 + 0.62*smoothstep(0.35, 2.0, aS)) * (0.55 + 0.45*tw); vS = aS;
}
`;

const STAR_FRAG = `
precision mediump float;
varying float vA; varying float vS;
void main(){
  float r = length(gl_PointCoord - 0.5);
  float m = smoothstep(0.5, 0.06, r) + smoothstep(0.5, 0.0, r)*0.5*smoothstep(1.2, 2.0, vS);
  gl_FragColor = vec4(vec3(0.95,0.93,1.0)*m*vA, m*vA);
}
`;

const SPRITE_VERT = `
attribute vec2 aPos;
uniform mat4 uProj, uView; uniform vec2 uSize; uniform float uRot;
varying vec2 vUv;
void main(){
  vUv = aPos + 0.5;
  vec2 p = aPos * uSize;
  float c = cos(uRot), s = sin(uRot);
  gl_Position = uProj * uView * vec4(c*p.x - s*p.y, s*p.x + c*p.y, 0.0, 1.0);
}
`;

// The sprites are canvas textures shown as sRGB, as a basic textured material would output them.
const SPRITE_FRAG = `
precision mediump float;
varying vec2 vUv; uniform sampler2D uTex; uniform float uOpacity;
vec3 toSRGB(vec3 c){ return mix(c*12.92, 1.055*pow(c, vec3(0.41666)) - 0.055, step(0.0031308, c)); }
void main(){ vec4 t = texture2D(uTex, vUv); gl_FragColor = vec4(toSRGB(t.rgb), t.a*uOpacity); }
`;

// [colour, width in device px, intensity, core, every nth strand]: a wide halo, a soft lit core, a hair-fine filament.
const PASSES: [number[], number, number, number, number][] = [
	[[0.24, 0.55, 1.0], 13.0, 0.16, 0.0, 2],
	[[0.62, 0.82, 1.0], 3.7, 0.74, 1.05, 1],
	[[0.82, 0.93, 1.0], 1.9, 0.26, 0.0, 3],
];
const BUNDLES = 34;
const LANES = 5;
const STRANDS = BUNDLES * LANES;
const POINTS = 84;
const TAU = Math.PI * 2;
const INTRO_SECONDS = 1.25;
const LABEL_SECONDS = 14;

function mulberry(seed: number) {
	let a = seed >>> 0;
	return () => {
		a = (a + 0x6d2b79f5) | 0;
		let t = Math.imul(a ^ (a >>> 15), 1 | a);
		t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
		return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
	};
}

const fract = (v: number) => v - Math.floor(v);
const clamp01 = (v: number) => Math.min(1, Math.max(0, v));
const easeOutCubic = (t: number) => 1 - (1 - t) ** 3;

// Each bundle owns five neighbouring lanes on a slightly jogged ring, so the field reads as one ordered system.
export function strandPoints() {
	const rnd = mulberry(20260705);
	const points = new Float32Array(STRANDS * POINTS * 3);
	const meta = [];
	for (let i = 0; i < STRANDS; i++) {
		const bundle = Math.floor(i / LANES);
		const laneIndex = i % LANES;
		const lane = (laneIndex - (LANES - 1) * 0.5) / (LANES - 1);
		const jog = fract(Math.sin(bundle * 12.9898) * 43758.5453);
		const th = ((bundle + 0.44 * (jog - 0.5)) / BUNDLES) * TAU;
		const c = Math.cos(th);
		const s = Math.sin(th);
		const nz = 0.2 * Math.sin(th * 2);
		const nl = Math.hypot(c, s, nz);
		const turn = 0.28 + 0.055 * Math.sin(bundle * 1.73);
		const reach = (1.28 + 0.84 * (0.5 + 0.5 * Math.sin(bundle * 2.17 + 0.45))) * (0.8 + 0.38 * (0.5 + 0.5 * Math.sin(bundle * 5.31 + laneIndex * 1.97)));
		const lift = lane * 0.2 + 0.035 * Math.sin(bundle * 1.31);
		meta.push({ phase: th + laneIndex * 0.48, wob: 0.0035 + rnd() * 0.006, gain: 0.68 + rnd() * 0.58, seed: rnd(), sway: [c / nl, s / nl, nz / nl] });
		for (let j = 0; j < POINTS; j++) {
			const t = j / (POINTS - 1);
			const e = t ** 1.08;
			const r = 0.016 + 0.026 * jog + reach * e;
			const angle = th + lane * 0.04 + turn * t ** 1.34 + 0.022 * Math.sin(Math.PI * t) * Math.sin(bundle * 0.91);
			const laneGap = lane * (0.004 + 0.054 * t ** 0.82);
			const o = (i * POINTS + j) * 3;
			points[o] = Math.cos(angle) * r - s * laneGap;
			points[o + 1] = Math.sin(angle) * r + c * laneGap;
			points[o + 2] = lift * e + 0.02 * Math.sin(Math.PI * t) * Math.sin(bundle * 1.19);
		}
	}
	return { points, meta };
}

function strandGeometry() {
	const { points, meta } = strandPoints();
	const cols: Record<string, number[]> = { position: [], aNext: [], aInfo: [], aSway: [], aSide: [], aWidth: [], aInt: [], aCore: [], aCol: [], aSeed: [] };
	const index: number[] = [];
	let base = 0;
	for (let i = 0; i < STRANDS; i++) {
		const m = meta[i];
		for (const [colour, width, intensity, core, nth] of PASSES) {
			if (i % nth !== 0) continue;
			for (let j = 0; j < POINTS; j++) {
				const o = (i * POINTS + j) * 3;
				const last = j === POINTS - 1;
				const n = last ? [2 * points[o] - points[o - 3], 2 * points[o + 1] - points[o - 2], 2 * points[o + 2] - points[o - 1]] : [points[o + 3], points[o + 4], points[o + 5]];
				for (const side of [-1, 1]) {
					cols.position.push(points[o], points[o + 1], points[o + 2]);
					cols.aNext.push(n[0], n[1], n[2]);
					cols.aInfo.push(j / (POINTS - 1), m.phase, m.wob);
					cols.aSway.push(m.sway[0], m.sway[1], m.sway[2]);
					cols.aSide.push(side);
					cols.aWidth.push(width);
					cols.aInt.push(intensity * m.gain);
					cols.aCore.push(core);
					cols.aCol.push(colour[0], colour[1], colour[2]);
					cols.aSeed.push(m.seed);
				}
			}
			for (let j = 0; j < POINTS - 1; j++) {
				const o = base + j * 2;
				index.push(o, o + 1, o + 2, o + 1, o + 3, o + 2);
			}
			base += POINTS * 2;
		}
	}
	return { cols, index: new Uint16Array(index), points };
}

// Column-major 4x4 matrices, only what the scene needs.
type Mat = Float32Array;
const multiply = (a: Mat, b: Mat) => {
	const out = new Float32Array(16);
	for (let c = 0; c < 4; c++) for (let r = 0; r < 4; r++) out[c * 4 + r] = a[r] * b[c * 4] + a[4 + r] * b[c * 4 + 1] + a[8 + r] * b[c * 4 + 2] + a[12 + r] * b[c * 4 + 3];
	return out;
};
const perspective = (fovY: number, aspect: number, near: number, far: number) => {
	const f = 1 / Math.tan(fovY / 2);
	return new Float32Array([f / aspect, 0, 0, 0, 0, f, 0, 0, 0, 0, (far + near) / (near - far), -1, 0, 0, (2 * far * near) / (near - far), 0]);
};
const translateZ = (z: number) => new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, z, 1]);
const rotateX = (a: number) => new Float32Array([1, 0, 0, 0, 0, Math.cos(a), Math.sin(a), 0, 0, -Math.sin(a), Math.cos(a), 0, 0, 0, 0, 1]);
const rotateY = (a: number) => new Float32Array([Math.cos(a), 0, -Math.sin(a), 0, 0, 1, 0, 0, Math.sin(a), 0, Math.cos(a), 0, 0, 0, 0, 1]);
const rotateZ = (a: number) => new Float32Array([Math.cos(a), Math.sin(a), 0, 0, -Math.sin(a), Math.cos(a), 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]);
const scale = (s: number) => new Float32Array([s, 0, 0, 0, 0, s, 0, 0, 0, 0, s, 0, 0, 0, 0, 1]);

function radialCanvas(size: number, stops: [number, string][]) {
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = size;
	const g = canvas.getContext('2d')!;
	const gradient = g.createRadialGradient(size / 2, size / 2, 0, size / 2, size / 2, size / 2);
	for (const [at, colour] of stops) gradient.addColorStop(at, colour);
	g.fillStyle = gradient;
	g.fillRect(0, 0, size, size);
	return canvas;
}

// The core's light, measured as luminance against radius: white-hot, falling off into blue.
function glowCanvas() {
	const profile: [number, number, string][] = [
		[0, 0.96, '255,255,255'], [0.036, 0.945, '255,255,255'], [0.064, 0.93, '253,253,255'], [0.091, 0.88, '248,249,255'],
		[0.118, 0.76, '238,241,255'], [0.145, 0.61, '218,228,255'], [0.182, 0.35, '182,199,255'], [0.227, 0.175, '148,172,255'],
		[0.282, 0.092, '120,148,255'], [0.364, 0.038, '98,126,250'], [0.455, 0.018, '82,108,240'], [0.591, 0.009, '72,96,232'],
		[0.773, 0.003, '64,88,225'], [1, 0, '64,88,225'],
	];
	return radialCanvas(512, profile.map(([at, alpha, rgb]) => [at, `rgba(${rgb},${alpha})`]));
}

function streakCanvas() {
	const size = 512;
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = size;
	const g = canvas.getContext('2d')!;
	const rnd = mulberry(1414);
	g.translate(size / 2, size / 2);
	g.globalCompositeOperation = 'lighter';
	for (let k = 0; k < 14; k++) {
		const a = (k / 14) * TAU + 0.11;
		const len = size * (0.26 + 0.22 * Math.abs(Math.sin(k * 2.7)));
		const wid = size * 0.0085 * (0.5 + rnd());
		const gradient = g.createLinearGradient(0, 0, len, 0);
		gradient.addColorStop(0, 'rgba(255,255,255,0.85)');
		gradient.addColorStop(0.25, 'rgba(224,232,255,0.28)');
		gradient.addColorStop(1, 'rgba(255,255,255,0)');
		g.save();
		g.rotate(a);
		g.fillStyle = gradient;
		g.beginPath();
		g.moveTo(0, -wid);
		g.lineTo(len, 0);
		g.lineTo(0, wid);
		g.closePath();
		g.fill();
		g.restore();
	}
	return canvas;
}

// A torn, warm cloud around the core in the product's ember, hollow at its centre so the core stays white.
function nebulaCanvas(rgb: [number, number, number]) {
	const size = 256;
	const rnd = mulberry(7717);
	const grids = [4, 8, 16, 32].map((n) => ({ n, v: Float32Array.from({ length: (n + 1) * (n + 1) }, rnd) }));
	const sample = ({ n, v }: { n: number; v: Float32Array }, u: number, w: number) => {
		const x = u * n;
		const y = w * n;
		const x0 = Math.min(n - 1, Math.floor(x));
		const y0 = Math.min(n - 1, Math.floor(y));
		const fx = x - x0;
		const fy = y - y0;
		const sx = fx * fx * (3 - 2 * fx);
		const sy = fy * fy * (3 - 2 * fy);
		const i = y0 * (n + 1) + x0;
		return (v[i] * (1 - sx) + v[i + 1] * sx) * (1 - sy) + (v[i + n + 1] * (1 - sx) + v[i + n + 2] * sx) * sy;
	};
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = size;
	const g = canvas.getContext('2d')!;
	const image = g.createImageData(size, size);
	for (let y = 0; y < size; y++) {
		for (let x = 0; x < size; x++) {
			const u = x / size;
			const w = y / size;
			let f = 0;
			let amp = 0.55;
			let total = 0;
			for (const grid of grids) {
				f += sample(grid, u, w) * amp;
				total += amp;
				amp *= 0.52;
			}
			f /= total;
			const d = Math.hypot(u - 0.5, (w - 0.5) * 1.06) * 2;
			const edge = 1 - Math.min(1, (d / 0.94) ** 2.1);
			let m = clamp01((f - 0.44) * 3.4 + edge * 1.35 - 0.55);
			m *= Math.max(0, 1 - (d / 0.96) ** 3.4);
			const hollow = clamp01((d - 0.16) / 0.3);
			m *= hollow * hollow * (3 - 2 * hollow);
			const i = (y * size + x) * 4;
			image.data.set([rgb[0], rgb[1], rgb[2], Math.round(m * 255)], i);
		}
	}
	g.putImageData(image, 0, 0);
	return canvas;
}

// The ember as the page resolves it (the canvas's own color is var(--brand) in the hero's dark scheme).
function emberRGB(canvas: HTMLCanvasElement): [number, number, number] {
	const probe = document.createElement('canvas').getContext('2d')!;
	probe.fillStyle = getComputedStyle(canvas).color;
	probe.fillRect(0, 0, 1, 1);
	const [r, g, b] = probe.getImageData(0, 0, 1, 1).data;
	return [r, g, b];
}

export function startLoom(canvas: HTMLCanvasElement, labels: HTMLElement[]): (() => void) | null {
	const gl = canvas.getContext('webgl', { antialias: true, alpha: false, powerPreference: 'high-performance' });
	if (!gl) return null;

	const program = (vert: string, frag: string) => {
		const p = gl.createProgram()!;
		for (const [type, source] of [[gl.VERTEX_SHADER, vert], [gl.FRAGMENT_SHADER, frag]] as const) {
			const shader = gl.createShader(type)!;
			gl.shaderSource(shader, source);
			gl.compileShader(shader);
			gl.attachShader(p, shader);
		}
		gl.linkProgram(p);
		if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p) ?? 'loom: link failed');
		return p;
	};
	const buffer = (data: BufferSource, target: number = gl.ARRAY_BUFFER) => {
		const b = gl.createBuffer()!;
		gl.bindBuffer(target, b);
		gl.bufferData(target, data, gl.STATIC_DRAW);
		return b;
	};
	const attribute = (p: WebGLProgram, name: string, b: WebGLBuffer, size: number) => {
		const at = gl.getAttribLocation(p, name);
		if (at < 0) return;
		gl.bindBuffer(gl.ARRAY_BUFFER, b);
		gl.enableVertexAttribArray(at);
		gl.vertexAttribPointer(at, size, gl.FLOAT, false, 0, 0);
	};
	const texture = (source: HTMLCanvasElement) => {
		const t = gl.createTexture()!;
		gl.bindTexture(gl.TEXTURE_2D, t);
		gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true);
		gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, source);
		gl.generateMipmap(gl.TEXTURE_2D);
		gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
		return t;
	};

	const field = program(`attribute vec2 aPos; varying vec2 vUv; void main(){ vUv = aPos*0.5 + 0.5; gl_Position = vec4(aPos, 0.999, 1.0); }`, BG_LIB + FIELD);
	const strands = program(STRAND_VERT, STRAND_FRAG);
	const stars = program(STAR_VERT, STAR_FRAG);
	const sprite = program(SPRITE_VERT, SPRITE_FRAG);

	const fieldBuffer = buffer(new Float32Array([-1, -1, 3, -1, -1, 3]));
	const quadBuffer = buffer(new Float32Array([-0.5, -0.5, 0.5, -0.5, -0.5, 0.5, -0.5, 0.5, 0.5, -0.5, 0.5, 0.5]));

	const geometry = strandGeometry();
	const strandBuffers = Object.entries(geometry.cols).map(([name, values]) => ({ name, size: values.length / geometry.cols.aSide.length, b: buffer(new Float32Array(values)) }));
	const indexBuffer = buffer(geometry.index, gl.ELEMENT_ARRAY_BUFFER);

	const starRnd = mulberry(4242);
	const starCount = 900;
	const starPos = new Float32Array(starCount * 3);
	const starSize = new Float32Array(starCount);
	for (let i = 0; i < starCount; i++) {
		starPos.set([(starRnd() * 2 - 1) * 2.6, (starRnd() * 2 - 1) * 1.55, -0.4 - starRnd() * 1.6], i * 3);
		starSize[i] = 0.35 + starRnd() ** 2.2 * 1.9;
	}
	const starPosBuffer = buffer(starPos);
	const starSizeBuffer = buffer(starSize);

	const glow = texture(glowCanvas());
	const streak = texture(streakCanvas());
	const nebula = texture(nebulaCanvas(emberRGB(canvas)));

	const u = (p: WebGLProgram, name: string) => gl.getUniformLocation(p, name);
	const camZ = 1 / Math.tan((22.5 * Math.PI) / 180);
	const view0 = translateZ(-camZ);
	let proj = perspective(Math.PI / 4, 1, 0.05, 60);
	let width = 0;
	let height = 0;
	let dpr = 1;
	let labelWidths: number[] = [];

	const resize = () => {
		const rect = canvas.getBoundingClientRect();
		dpr = Math.min(window.devicePixelRatio || 1, 1.5);
		width = rect.width;
		height = rect.height;
		canvas.width = Math.max(1, Math.round(width * dpr));
		canvas.height = Math.max(1, Math.round(height * dpr));
		proj = perspective(Math.PI / 4, width / Math.max(height, 1), 0.05, 60);
		labelWidths = labels.map((label) => label.offsetWidth);
	};

	const drawSprite = (tex: WebGLTexture, view: Mat, size: [number, number], rot: number, opacity: number) => {
		gl.useProgram(sprite);
		attribute(sprite, 'aPos', quadBuffer, 2);
		gl.uniformMatrix4fv(u(sprite, 'uProj'), false, proj);
		gl.uniformMatrix4fv(u(sprite, 'uView'), false, view);
		gl.uniform2f(u(sprite, 'uSize'), size[0], size[1]);
		gl.uniform1f(u(sprite, 'uRot'), rot);
		gl.uniform1f(u(sprite, 'uOpacity'), opacity);
		gl.bindTexture(gl.TEXTURE_2D, tex);
		gl.drawArrays(gl.TRIANGLES, 0, 6);
	};

	// A label rides its strand inward and dissolves into the core; positions follow the scene's own rotation.
	const labelStrands = [9, 12, 16, 18, 26, 33].map((bundle) => bundle * LANES + 2);
	const placeLabels = (t: number, group: Mat, intro: number) => {
		const mvp = multiply(proj, multiply(view0, multiply(group, scale(0.3 + 0.7 * intro))));
		labels.forEach((label, k) => {
			const strand = labelStrands[k % labelStrands.length];
			const p = fract(t / LABEL_SECONDS + k / labels.length);
			const along = 0.62 - p * 0.5;
			const j = Math.round(along * (POINTS - 1));
			const o = (strand * POINTS + j) * 3;
			const [x, y, z] = [geometry.points[o], geometry.points[o + 1], geometry.points[o + 2]];
			const cw = mvp[3] * x + mvp[7] * y + mvp[11] * z + mvp[15];
			const sx = ((mvp[0] * x + mvp[4] * y + mvp[8] * z + mvp[12]) / cw) * 0.5 + 0.5;
			const sy = 0.5 - ((mvp[1] * x + mvp[5] * y + mvp[9] * z + mvp[13]) / cw) * 0.5;
			// A label fades out near the edges rather than being cut off by them.
			const left = sx * width;
			const edge = clamp01((left - 8) / 32) * clamp01((width - left - (labelWidths[k] ?? 0) - 8) / 32);
			const alpha = clamp01((0.62 - along) / 0.1) * clamp01((along - 0.14) / 0.12) * edge * intro;
			label.style.transform = `translate3d(${left.toFixed(1)}px, ${(sy * height).toFixed(1)}px, 0)`;
			label.style.opacity = alpha.toFixed(3);
		});
	};

	let frame = 0;
	let running = false;
	let visible = true;
	let started = 0;
	const t0 = performance.now();

	const render = (now: number) => {
		const t = (now - t0) / 1000;
		if (!started) started = t;
		const intro = easeOutCubic(clamp01((t - started) / INTRO_SECONDS));
		const group = multiply(rotateX(Math.cos(t * 0.12) * 0.055), multiply(rotateY(Math.sin(t * 0.15) * 0.11), rotateZ(t * 0.013)));
		const groupView = multiply(view0, group);

		gl.viewport(0, 0, canvas.width, canvas.height);
		gl.disable(gl.DEPTH_TEST);
		gl.disable(gl.CULL_FACE);
		gl.disable(gl.BLEND);

		gl.useProgram(field);
		attribute(field, 'aPos', fieldBuffer, 2);
		gl.uniform1f(u(field, 'uTime'), t);
		gl.uniform2f(u(field, 'uRes'), canvas.width, canvas.height);
		gl.uniform1f(u(field, 'uWarp'), 0.105);
		gl.uniform1f(u(field, 'uGrain'), 0.052);
		gl.drawArrays(gl.TRIANGLES, 0, 3);

		gl.enable(gl.BLEND);
		gl.blendFunc(gl.SRC_ALPHA, gl.ONE);

		gl.useProgram(stars);
		attribute(stars, 'position', starPosBuffer, 3);
		attribute(stars, 'aS', starSizeBuffer, 1);
		gl.uniformMatrix4fv(u(stars, 'uProj'), false, proj);
		gl.uniformMatrix4fv(u(stars, 'uView'), false, view0);
		gl.uniform1f(u(stars, 'uTime'), t);
		gl.uniform1f(u(stars, 'uPx'), dpr);
		gl.drawArrays(gl.POINTS, 0, starCount);

		drawSprite(nebula, groupView, [0.78 * (0.94 + Math.sin(t * 0.23) * 0.05), 0.73 * (0.94 + Math.sin(t * 0.23) * 0.05)], -t * 0.017, intro * 0.15);

		gl.useProgram(strands);
		for (const { name, size, b } of strandBuffers) attribute(strands, name, b, size);
		gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, indexBuffer);
		gl.uniformMatrix4fv(u(strands, 'uProj'), false, proj);
		gl.uniformMatrix4fv(u(strands, 'uView'), false, groupView);
		gl.uniform1f(u(strands, 'uTime'), t);
		gl.uniform1f(u(strands, 'uIntro'), intro);
		gl.uniform2f(u(strands, 'uRes'), canvas.width, canvas.height);
		gl.drawElements(gl.TRIANGLES, geometry.index.length, gl.UNSIGNED_SHORT, 0);
		for (const { name } of strandBuffers) {
			const at = gl.getAttribLocation(strands, name);
			if (at >= 0) gl.disableVertexAttribArray(at);
		}

		const s = 0.3 + 0.7 * intro;
		const streakSize = 0.62 * s * (0.92 + Math.sin(t * 1.7) * 0.07);
		drawSprite(streak, groupView, [streakSize, streakSize], -t * 0.05, 0.07 * intro);
		const coreSize = ((2 * 220) / 513) * s * (1 + Math.sin(t * 1.35) * 0.035 + Math.sin(t * 0.61) * 0.02);
		drawSprite(glow, groupView, [coreSize, coreSize], 0, intro);

		placeLabels(t, group, intro);
		if (!canvas.dataset.ready) canvas.dataset.ready = '';
	};

	const tick = (now: number) => {
		render(now);
		frame = requestAnimationFrame(tick);
	};
	const sync = () => {
		const run = visible && !document.hidden;
		if (run === running) return;
		running = run;
		if (run) frame = requestAnimationFrame(tick);
		else cancelAnimationFrame(frame);
	};

	resize();
	const resizer = new ResizeObserver(resize);
	resizer.observe(canvas);
	const watcher = new IntersectionObserver(([entry]) => {
		visible = entry.isIntersecting;
		sync();
	});
	watcher.observe(canvas);
	document.addEventListener('visibilitychange', sync);
	canvas.addEventListener('webglcontextlost', () => stop());
	sync();

	const stop = () => {
		cancelAnimationFrame(frame);
		running = false;
		resizer.disconnect();
		watcher.disconnect();
		document.removeEventListener('visibilitychange', sync);
	};
	return stop;
}
