import { type ConfigPlugin, withMainApplication } from "expo/config-plugins";

const packages = "        PackageList(this).packages.apply {\n";
const application = "class MainApplication : Application(), ReactApplication {\n";

const wrapThem = `          replaceAll {
            when (it) {
              is io.livekit.reactnative.webrtc.LKRNWebRTCModulePackage -> OnFirstHuddle(it, "LKRNWebRTCModule") { liveKit }
              is com.livekit.reactnative.LivekitReactNativePackage -> OnFirstHuddle(it, "LivekitReactNativeModule") { liveKit }
              else -> it
            }
          }
`;

// What @livekit/react-native-expo-plugin does as the app starts; package.json leaves its Android half out of autolinking.
const setUp = `  private val liveKit by lazy { com.livekit.reactnative.LiveKitReactNative.setup(this) }

`;

const onFirstHuddle = `
// React Native makes the modules of a package of this older kind before it runs any JavaScript, and WebRTC's loads 16 MB of native code and starts its threads.
private class OnFirstHuddle(
  private val livekit: com.facebook.react.ReactPackage,
  private val module: String,
  private val setUp: () -> Unit,
) : com.facebook.react.BaseReactPackage() {
  override fun getModule(name: String, reactContext: com.facebook.react.bridge.ReactApplicationContext): com.facebook.react.bridge.NativeModule? {
    if (name != module) return null
    setUp()
    @Suppress("DEPRECATION")
    return livekit.createNativeModules(reactContext).firstOrNull { it.name == name }
  }

  override fun getReactModuleInfoProvider() = com.facebook.react.module.model.ReactModuleInfoProvider {
    mapOf(module to com.facebook.react.module.model.ReactModuleInfo(module, module, false, false, false, false))
  }

  override fun createViewManagers(reactContext: com.facebook.react.bridge.ReactApplicationContext) = livekit.createViewManagers(reactContext)
}
`;

const withHuddlesOnDemand: ConfigPlugin = (config) =>
  withMainApplication(config, (main) => {
    const { contents } = main.modResults;
    if (contents.includes("OnFirstHuddle")) {
      return main;
    }
    if (!contents.includes(packages) || !contents.includes(application)) {
      throw new Error("withHuddlesOnDemand: MainApplication has no package list to change");
    }
    main.modResults.contents = contents.replace(application, application + setUp).replace(packages, packages + wrapThem) + onFirstHuddle;
    return main;
  });

export default withHuddlesOnDemand;
