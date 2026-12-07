// The home page's scroll motion: headings wipe up out of their masks, blocks fade up, and the statement's words light
// as it crosses the screen. Under reduced motion everything lands at its end state at once.

export function paintCount(top: number, viewport: number, words: number) {
	const progress = Math.min(1, Math.max(0, (viewport - top - viewport * 0.24) / (viewport * 0.62)));
	return Math.round(progress * (words + 2));
}

export function startReveals(reduced: boolean) {
	const blocks = [...document.querySelectorAll<HTMLElement>('.home .up, .home [data-rv]')];
	const statement = document.querySelector<HTMLElement>('[data-paint]');
	const words = statement ? [...statement.querySelectorAll<HTMLElement>('.w')] : [];

	if (reduced) {
		for (const block of blocks) block.classList.add('on');
		for (const word of words) word.classList.add('on');
		return;
	}

	// A heading line starts clipped out of its mask, where an observer never sees it, so the mask is what is watched.
	const targets = new Map(blocks.map((block) => [block.closest('.mask') ?? block, block]));
	const seen = new IntersectionObserver(
		(entries) => {
			for (const entry of entries) {
				if (!entry.isIntersecting) continue;
				targets.get(entry.target)?.classList.add('on');
				seen.unobserve(entry.target);
			}
		},
		{ rootMargin: '0px 0px -12% 0px' },
	);
	for (const target of targets.keys()) seen.observe(target);

	if (!statement) return;
	let queued = false;
	const paint = () => {
		queued = false;
		const n = paintCount(statement.getBoundingClientRect().top, innerHeight, words.length);
		words.forEach((word, i) => word.classList.toggle('on', i < n));
	};
	const queue = () => {
		if (queued) return;
		queued = true;
		requestAnimationFrame(paint);
	};
	addEventListener('scroll', queue, { passive: true });
	addEventListener('resize', queue);
	paint();
}
