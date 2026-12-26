import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./enlace.css";
import { EnlaceApp } from "./App";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <EnlaceApp />
  </StrictMode>,
);
