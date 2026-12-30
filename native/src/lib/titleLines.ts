import { PixelRatio } from "react-native";

// A row's title keeps to one line, and takes a second once the reader's text size would leave it a few words.
export const titleLines = () => (PixelRatio.getFontScale() >= 1.25 ? 2 : 1);
