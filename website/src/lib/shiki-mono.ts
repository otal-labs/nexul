import type { HighlightsOptions } from 'fumadocs-core/highlight/highlights';

const ink = '#d4d4d4';
const bright = { color: '#f5f5f5' };
const quiet = { color: '#7c7c7c' };

// Code is the app's console in both modes: dark, with emphasis from a grey ramp and never a hue, so no token reads as
// state or as the ember's "act here".
export const codeTheme: NonNullable<HighlightsOptions['theme']> = {
	name: 'nexul-console',
	appearance: 'dark',
	style: {
		'editor.background': '#0b0b0b',
		'editor.foreground': ink,
		syntax: {
			comment: { ...quiet, font_style: 'italic' },
			keyword: bright,
			tag: bright,
			function: bright,
			type: bright,
			punctuation: quiet,
			operator: quiet,
			'keyword.operator': quiet,
		},
	},
};
