// 把 Tauri 时代的 window.__TAURI__ 接口桥接到 MyGo 运行时（window.mygo）。
// 这是经典同步脚本，必须在 index.html 的主 <script> 之前加载：主脚本解析时
// 立即读取 window.__TAURI__.core.invoke。window.mygo 由 MyGo 在文档开始时注入，
// 这里仍在调用时才取，便于在普通浏览器里打开开发服务器时给出可读错误。
(function () {
  'use strict';

  function runtime() {
    var rt = window.mygo;
    if (!rt) throw 'mygo: 运行时不存在，请在 AGY Switch 窗口中打开此页面';
    return rt;
  }

  // Tauri 的 invoke 失败时 reject 一个纯字符串；MyGo 的 call 抛 CallError
  // （name 为 "CallError"，message 为 Go 返回的错误文本）。还原成纯字符串，
  // 让前端 String(e) 不带 "Error:" / "CallError:" 前缀。
  function plain(e) {
    return e && typeof e.message === 'string' ? e.message : String(e);
  }

  function invoke(cmd, args) {
    var payload = args == null ? {} : args;
    return new Promise(function (resolve, reject) {
      try {
        runtime().call('Bridge.Invoke', cmd, payload).then(resolve, function (e) { reject(plain(e)); });
      } catch (e) {
        reject(plain(e));
      }
    });
  }

  function windowCall(name) {
    return function () {
      try {
        return runtime().window[name]().catch(function (e) { throw plain(e); });
      } catch (e) {
        return Promise.reject(plain(e));
      }
    };
  }

  var currentWindow = Object.freeze({
    minimize: windowCall('minimize'),
    toggleMaximize: windowCall('toggleMaximize'),
    isMaximized: windowCall('isMaximized'),
    close: windowCall('close'),
  });

  window.__TAURI__ = Object.freeze({
    core: Object.freeze({ invoke: invoke }),
    window: Object.freeze({ getCurrentWindow: function () { return currentWindow; } }),
  });
})();
