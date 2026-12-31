import { demo } from "@kipit-labs/kipitidy/demo-vite";
import { mergeConfig } from "vite";

import app from "./vite.config";

const light = { ink: "#2e1526", track: "#efdbe6", bar: "#c81e6f" };
const dark = { ink: "#fbeaf3", track: "#48283b", bar: "#ff4fa3", ground: "#170b13" };

export default mergeConfig(app, { plugins: [demo({ id: "kipitid", icon: "/logo.svg", light, dark })] });
