import type { Glyph, GlyphProps } from '@/components/ui/glyphs';
import { TextClassContext } from '@/components/ui/text';
import { cn } from '@/lib/utils';
import * as React from 'react';
import { withUniwind } from 'uniwind';

function IconImpl({ as: GlyphComponent, size, color, style, 'aria-label': label }: GlyphProps & { as: Glyph }) {
  return (
    <GlyphComponent
      size={size}
      color={color}
      style={style}
      aria-label={label}
    />
  );
}

const StyledIcon = withUniwind(IconImpl, {
  size: {
    fromClassName: 'className',
    styleProperty: 'width',
  },
  color: {
    fromClassName: 'className',
    styleProperty: 'color',
  },
  // The icon's own classes alone: a button's text classes would underline it with the label.
  style: {
    fromClassName: 'ownClassName',
  },
});

// A glyph sized and coloured by class: `<Icon as={ArrowUp} className="size-4 text-destructive" />`.
function Icon({ className = '', ...props }: GlyphProps & { as: Glyph; className?: string }) {
  const textClass = React.useContext(TextClassContext);
  return <StyledIcon className={cn('text-foreground size-5', textClass, className)} ownClassName={className} {...props} />;
}

export { Icon };
