import React from "react";
import { createRoot } from "react-dom/client";
import Root from "./Root";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./themes.css";
import "./style.css";
import "./ui/controls.css";
import "./ui/markdown.css";
import "./shell/shell.css";
import "./chat/chat.css";
import "./chat/details.css";
import "./settings/settings.css";
import "./history/history.css";
import "./board/board.css";
import "./usage/usage.css";
import "./github/github.css";
import "./ui/motion.css";
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Root />
  </React.StrictMode>,
);
