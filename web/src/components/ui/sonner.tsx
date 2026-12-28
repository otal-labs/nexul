import { Toaster as Sonner, type ToasterProps } from "sonner";

import { useThemeStore } from "@/stores/themeStore";

// The surface, status icons and motion live in index.css (Toasts), where they can outrank the library's own styles.
const Toaster = ({ ...props }: ToasterProps) => {
  const theme = useThemeStore((s) => s.theme);

  return (
    <Sonner
      theme={theme}
      className="toaster group"
      gap={8}
      {...props}
    />
  );
};

export { Toaster };
