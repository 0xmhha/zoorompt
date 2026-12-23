import React from "react";
import { createRoot } from "react-dom/client";
import "./styles/tokens.css";
import "./styles/layout.css";
import { extractAndStripAuthCode } from "./authBootstrap";
import { App } from "./App";

// D-18 & RT-01: Extract #code and IMMEDIATELY strip URL fragment BEFORE React mounts or any fetch fires.
const initialAuthCode = extractAndStripAuthCode(window.location, window.history);

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root mount container");
}

createRoot(rootEl).render(
  <React.StrictMode>
    <App initialAuthCode={initialAuthCode} />
  </React.StrictMode>,
);
