import { type ConfigPlugin, withMainApplication } from "expo/config-plugins";

const start = "    loadReactNative(this)\n";

// 64 is OkHttp's own total, and below the 100 or more streams a proxy takes on one HTTP/2 connection.
const AT_ONCE = 64;

// The pool holds as many, or a server without HTTP/2 is dialled again for all but five requests of every burst.
const openRequests = `    // OkHttp sends a host five requests at a time, HTTP/2 or not, so a screen's reads would wait in waves of five.
    val requests = com.facebook.react.modules.network.OkHttpClientProvider.createClientBuilder(this)
      .dispatcher(okhttp3.Dispatcher().apply { maxRequestsPerHost = ${AT_ONCE} })
      .connectionPool(okhttp3.ConnectionPool(${AT_ONCE}, 5, java.util.concurrent.TimeUnit.MINUTES))
      .build()
    // Every client shares its cache folder and its connections; only the cookies are each one's own, since closing one empties them.
    com.facebook.react.modules.network.OkHttpClientProvider.setOkHttpClientFactory {
      requests.newBuilder().cookieJar(com.facebook.react.modules.network.ReactCookieJarContainer()).build()
    }
`;

const withOpenRequests: ConfigPlugin = (config) =>
  withMainApplication(config, (application) => {
    const { contents } = application.modResults;
    if (contents.includes("setOkHttpClientFactory")) {
      return application;
    }
    if (!contents.includes(start)) {
      throw new Error("withOpenRequests: MainApplication has no loadReactNative(this) to go before");
    }
    application.modResults.contents = contents.replace(start, openRequests + start);
    return application;
  });

export default withOpenRequests;
