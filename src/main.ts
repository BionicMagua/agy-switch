// Vite 入口。界面逻辑仍在 index.html 的内联脚本里，经 public/bridge.js 提供的
// window.__TAURI__ 兼容层调用 Go 后端；这里只标记页面是否运行在 MyGo 窗口中。
import { isMyGo } from "mygo-runtime";

if (isMyGo()) document.documentElement.dataset.mygo = "";
