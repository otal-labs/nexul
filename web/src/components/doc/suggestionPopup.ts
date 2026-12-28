import { useImperativeHandle, useState, type ForwardRefExoticComponent, type Ref, type RefAttributes } from "react";
import { ReactRenderer } from "@tiptap/react";
import type { SuggestionKeyDownProps, SuggestionProps } from "@tiptap/suggestion";

export interface SuggestionListRef {
  onKeyDown: (props: SuggestionKeyDownProps) => boolean;
}

type SuggestionList<T> = ForwardRefExoticComponent<SuggestionProps<T> & RefAttributes<SuggestionListRef>>;

// Mounts a list into the suggestion plugin's floating element; mount() owns positioning.
export const suggestionPopup = <T>(List: SuggestionList<T>) => () => {
  let component: ReactRenderer<SuggestionListRef> | null = null;
  let unmount: (() => void) | null = null;

  return {
    onStart: (props: SuggestionProps<T>) => {
      component = new ReactRenderer(List, { props, editor: props.editor });
      unmount = props.mount(component.element);
    },
    onUpdate: (props: SuggestionProps<T>) => component?.updateProps(props),
    onKeyDown: (props: SuggestionKeyDownProps) => component?.ref?.onKeyDown(props) ?? false,
    onExit: () => {
      unmount?.();
      component?.destroy();
    },
  };
};

// The editor keeps the focus, so it hands the popup its arrow keys and Enter; new items start again at the first.
export const useSuggestionKeys = <T>({ items, command }: SuggestionProps<T>, ref: Ref<SuggestionListRef>) => {
  const [selection, setSelection] = useState({ items, index: 0 });
  const selectedIndex = selection.items === items ? selection.index : 0;

  const selectItem = (index: number) => {
    const item = items[index];
    if (item) command(item);
  };

  useImperativeHandle(ref, () => ({
    onKeyDown: ({ event }) => {
      if (items.length === 0) return false;
      if (event.key === "ArrowUp") {
        setSelection({ items, index: (selectedIndex + items.length - 1) % items.length });
        return true;
      }
      if (event.key === "ArrowDown") {
        setSelection({ items, index: (selectedIndex + 1) % items.length });
        return true;
      }
      if (event.key === "Enter") {
        selectItem(selectedIndex);
        return true;
      }
      return false;
    },
  }));

  return { selectedIndex, selectItem };
};
