
export const guide = (slug: string) => (slug === 'index' ? 'docs/guide' : `docs/guide/${slug}`);

export const guideGroups = [
	{ label: 'Get started', items: [guide('index'), guide('install'), guide('setup-wizard'), guide('github-app'), guide('upgrade'), guide('backups'), guide('enterprise-license'), guide('single-sign-on'), guide('branding'), guide('audit-log')] },
	{
		label: 'Deploy',
		items: [
			guide('runners'),
			guide('stacks-and-deploys'),
			guide('creating-stacks'),
			guide('deploying'),
			guide('branch-deploys'),
			guide('stacks-file'),
			guide('stack-jobs'),
			guide('external-secrets'),
			guide('topology-and-dns'),
			guide('stack-health'),
			guide('outages'),
			guide('logs'),
			guide('error-tracking'),
			guide('status-page'),
			guide('stack-catalog'),
		],
	},
	{
		label: 'Work together',
		items: [
			guide('projects-and-repositories'),
			guide('importing'),
			guide('exporting'),
			guide('people-and-access'),
			guide('welcome-wizard'),
			guide('docs-tickets-and-board'),
			guide('what-shipped'),
			guide('releases'),
			guide('ci-test-reports'),
			guide('visual-checks'),
			guide('public-docs'),
			guide('feedback-board'),
			guide('chat-and-voice'),
			guide('bots'),
			guide('notifications'),
			guide('calendar'),
			guide('email'),
			guide('email-to-ticket'),
			guide('intake-form'),
			guide('automations'),
		],
	},
	{
		label: 'Agents',
		items: [
			guide('paired-computers'),
			guide('computer-setup'),
			guide('agent-server'),
			guide('plays'),
			guide('running-plays'),
			guide('built-in-plays'),
			guide('writing-plays'),
			guide('auto-plays'),
			guide('pipelines'),
			guide('secrets-in-trails'),
			guide('interview'),
			guide('memories'),
			guide('mcp-server'),
			guide('triage'),
		],
	},
	{ label: 'Reference', items: [guide('api-and-tokens'), guide('desktop-app'), guide('phone-app')] },
];

// Contributing pages are not listed by hand: every page in the directory, ordered by its sidebar.order.
export const contributingGroup = { label: 'Contributing', directory: 'docs/contributing' };
