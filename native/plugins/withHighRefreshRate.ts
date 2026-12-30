import { type ConfigPlugin, withMainActivity } from "expo/config-plugins";

const onCreate = "super.onCreate(null)\n";

// The platform's own frame rate boost on touch (API 35) is on by default, and nothing here turns it off.
const preferFastestMode = `
  // Some vendors hold an app they don't know at 60 Hz unless its window asks for the panel's fastest mode.
  @Suppress("DEPRECATION")
  private fun preferFastestMode() {
    val screen = (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) display else windowManager.defaultDisplay) ?: return
    val current = screen.mode
    val fastest = screen.supportedModes
      .filter { it.physicalWidth == current.physicalWidth && it.physicalHeight == current.physicalHeight }
      .maxByOrNull { it.refreshRate } ?: return
    window.attributes = window.attributes.apply { preferredDisplayModeId = fastest.modeId }
  }
`;

const withHighRefreshRate: ConfigPlugin = (config) =>
  withMainActivity(config, (activity) => {
    const { contents } = activity.modResults;
    if (contents.includes("preferFastestMode")) {
      return activity;
    }
    const call = contents.indexOf(onCreate);
    const end = contents.indexOf("  }\n", call);
    if (call === -1 || end === -1) {
      throw new Error("withHighRefreshRate: MainActivity has no super.onCreate(null) to follow");
    }
    const after = call + onCreate.length;
    activity.modResults.contents = `${contents.slice(0, after)}    preferFastestMode()\n${contents.slice(after, end + 4)}${preferFastestMode}${contents.slice(end + 4)}`;
    return activity;
  });

export default withHighRefreshRate;
