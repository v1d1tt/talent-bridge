import "./styles.css";

import { render } from "@solidjs/web";
import { App } from "./App";

const root = document.getElementById("app");
if (!root) throw new Error("Missing #app");

// The public pages are served with their text already in #app, for search
// bots (scripts/pages.mjs). render() adds to what is there, so clear it.
root.replaceChildren();
render(() => <App />, root);
