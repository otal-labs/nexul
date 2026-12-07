// The home page's scroll motion: each block fades up once as it enters. Under reduced motion they land at once.
export function startReveals(reduced: boolean) {
	const blocks = [...document.querySelectorAll<HTMLElement>('.home .up')];
	if (reduced) {
		for (const block of blocks) block.classList.add('on');
		return;
	}
	const seen = new IntersectionObserver(
		(entries) => {
			for (const entry of entries) {
				if (!entry.isIntersecting) continue;
				entry.target.classList.add('on');
				seen.unobserve(entry.target);
			}
		},
		{ rootMargin: '0px 0px -10% 0px' },
	);
	for (const block of blocks) seen.observe(block);
}
