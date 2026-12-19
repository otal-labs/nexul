import { TextInput } from "react-native";

// The doc's text in a field that only selects: a phone's Text reports no selection, while a field reports its range.
export const SelectableDocText = ({ text, onQuote }: { text: string; onQuote: (quote: string) => void }) => (
  <TextInput
    multiline
    value={text}
    showSoftInputOnFocus={false}
    scrollEnabled
    aria-label="Doc text"
    onSelectionChange={({ nativeEvent: { selection } }) => onQuote(text.slice(selection.start, selection.end).trim())}
    className="max-h-80 rounded-xl border border-border bg-card px-4 py-3 text-body leading-[22px] text-foreground"
    textAlignVertical="top"
  />
);
