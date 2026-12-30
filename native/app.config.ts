import { existsSync } from "node:fs";
import type { ExpoConfig } from "expo/config";

// The update server's certificate, downloaded from its dashboard once the app exists there; until then updates are unsigned.
const certificate = "./certs/certificate.pem";

// Firebase's FCM credentials file, path supplied by the build environment; until the owner runs the push setup, builds go without it.
const googleServicesFile = process.env.NEXUL_GOOGLE_SERVICES_JSON;


// Android needs the family declared once with its weights; iOS reads the family from the files.
const fonts = [
  {
    // Its … is set narrower (scripts/buildFonts.py): Android leaves room for its own font's and cut the last dot off.
    fontFamily: "Inter",
    fontDefinitions: [
      { path: "./assets/fonts/Inter-Regular.ttf", weight: 400 },
      { path: "./assets/fonts/Inter-Medium.ttf", weight: 500 },
      { path: "./assets/fonts/Inter-SemiBold.ttf", weight: 600 },
    ],
  },
  {
    // Without its ligatures (scripts/buildFonts.py), so === in a sentence reads as three signs.
    fontFamily: "JetBrains Mono",
    fontDefinitions: [
      { path: "./assets/fonts/JetBrains-Mono-Regular.ttf", weight: 400 },
      { path: "./assets/fonts/JetBrains-Mono-Medium.ttf", weight: 500 },
    ],
  },
  {
    // The icons, one glyph each (scripts/buildGlyphs.py).
    fontFamily: "Nexul Glyphs",
    fontDefinitions: [{ path: "./assets/fonts/Nexul-Glyphs.ttf", weight: 400 }],
  },
  {
    // A static cut of Inter at its display size (opsz 32, wght 600): Android does not apply variable axes reliably.
    fontFamily: "Inter Display",
    fontDefinitions: [{ path: "./assets/fonts/Inter-Display.ttf", weight: 600 }],
  },
];

const version = "0.2.1";
// Android only installs an update with a higher build number, so derive it from the version and every release climbs.
const [major = 0, minor = 0, patch = 0] = version.split(".").map(Number);
const buildNumber = major * 10000 + minor * 100 + patch;

const MICROPHONE_USE = "Nexul uses the microphone when you join a huddle.";

const config: ExpoConfig = {
  name: "Nexul",
  slug: "nexul",
  version,
  scheme: "nexul",
  orientation: "portrait",
  userInterfaceStyle: "automatic",
  icon: "./assets/icon.png",
  ios: {
    bundleIdentifier: "io.nexul.app",
    buildNumber: String(buildNumber),
    infoPlist: { ITSAppUsesNonExemptEncryption: false },
  },
  android: {
    package: "io.nexul.app",
    // The answers kept on the phone (ADR 0612) never leave it in a backup.
    allowBackup: false,
    adaptiveIcon: {
      foregroundImage: "./assets/adaptive-foreground.png",
      monochromeImage: "./assets/adaptive-monochrome.png",
      backgroundColor: "#060709",
    },
    versionCode: buildNumber,
    ...(googleServicesFile && existsSync(googleServicesFile) && { googleServicesFile }),
  },
  runtimeVersion: { policy: "appVersion" },
  updates: {
    url: process.env.NEXUL_UPDATES_URL ?? "",
    requestHeaders: {
      "expo-channel-name": "production",
      "expo-app-id": process.env.NEXUL_UPDATES_APP_ID ?? "",
    },
    ...(existsSync(certificate) && {
      codeSigningCertificate: certificate,
      codeSigningMetadata: { keyid: "main", alg: "rsa-v1_5-sha256" },
    }),
  },
  // Tells one build from the next where no update id does (ADR 0612).
  extra: { builtAt: new Date().toISOString(), eas: { projectId: process.env.NEXUL_EAS_PROJECT_ID ?? "" } },
  plugins: [
    "expo-router",
    "./plugins/withReleaseSigning",
    "./plugins/withAndroidShrink",
    "./plugins/withHighRefreshRate",
    "./plugins/withOpenRequests",
    "./plugins/withHuddlesOnDemand",
    "expo-secure-store",
    "@react-native-community/datetimepicker",
    // Android tints the white silhouette with this color; the muted foreground token reads on both the light and dark shade.
    ["expo-notifications", { icon: "./assets/notification-icon.png", color: "#9ea1a8" }],
    [
      "expo-splash-screen",
      {
        image: "./assets/splash-icon.png",
        backgroundColor: "#edeef1",
        imageWidth: 200,
        dark: { image: "./assets/splash-icon-dark.png", backgroundColor: "#060709" },
      },
    ],
    [
      "expo-camera",
      {
        cameraPermission: "Nexul scans the connect code shown on your Devices page.",
        // The camera never records sound; this is the iOS string a huddle's microphone needs.
        microphonePermission: MICROPHONE_USE,
        recordAudioAndroid: false,
      },
    ],
    "@livekit/react-native-expo-plugin",
    [
      "expo-font",
      {
        android: { fonts },
        ios: { fonts: fonts.flatMap((f) => f.fontDefinitions.map((d) => d.path)) },
      },
    ],
  ],
  experiments: { typedRoutes: true, reactCompiler: true },
};

export default config;
