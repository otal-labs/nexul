// Android turns a paragraph by its own first letter; iOS has to be told, and so does the row a bullet or a quote's edge sits in.
export const rtlText = { writingDirection: "rtl" } as const;
export const rtlRow = { direction: "rtl" } as const;
