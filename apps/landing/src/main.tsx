import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./styles.css";

// The panel used to live at the root: an old link such as /#/service goes on to the panel.
if (location.hash.startsWith("#/")) location.replace(`/panel${location.hash}`);
else createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
