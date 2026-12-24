import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../styles/index.css";
import { BoothApp } from "./App";

// The booth scrolls inside its pages, never the page itself: without the panel's stable gutter for a page scrollbar,
// nothing leaves an empty strip at the right edge (the window's own title bar reaches it).
document.documentElement.style.scrollbarGutter = "auto";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BoothApp />
  </StrictMode>,
);
