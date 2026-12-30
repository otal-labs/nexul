import { DarkTheme, DefaultTheme, type Theme } from "expo-router/react-navigation";
import { useCSSVariable, useUniwind } from "uniwind";

// The ground behind every screen is painted by React Navigation, which cannot read the stylesheet; it draws nothing else here.
export const useNavigationTheme = (): Theme => {
  const base = useUniwind().theme === "dark" ? DarkTheme : DefaultTheme;
  const [background] = useCSSVariable(["--color-background"]);
  return { ...base, colors: { ...base.colors, background: String(background ?? base.colors.background) } };
};
