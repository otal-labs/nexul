import { beforeEach, describe, expect, it } from "vitest";

import { ThemeName } from "@/enums/Theme";
import { useThemeStore } from "@/stores/themeStore";

describe("themeStore", () => {
  beforeEach(() => {
    document.documentElement.classList.remove("dark");
    useThemeStore.setState({ theme: ThemeName.Light });
    localStorage.clear();
  });

  it("setTheme applies the dark class to documentElement", () => {
    useThemeStore.getState().setTheme(ThemeName.Dark);
    expect(useThemeStore.getState().theme).toBe(ThemeName.Dark);
    // eslint-disable-next-line no-restricted-syntax -- the dark class on <html> is the store's output: Tailwind's dark variant keys on it.
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("setTheme to light removes the dark class", () => {
    useThemeStore.getState().setTheme(ThemeName.Dark);
    useThemeStore.getState().setTheme(ThemeName.Light);
    // eslint-disable-next-line no-restricted-syntax -- the dark class on <html> is the store's output: Tailwind's dark variant keys on it.
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });
});
