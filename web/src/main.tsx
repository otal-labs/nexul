import "./lib/noEval";
import "@fontsource-variable/fraunces/full.css";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { installBrowserLogs } from "./lib/browserLogs";
import { keepFocusWhileBusy } from "./lib/keepFocus";
import "./lib/motion";
import "./index.css";

installBrowserLogs();
keepFocusWhileBusy();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
