import fs from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';

const html = fs.readFileSync(new URL('../index.html', import.meta.url), 'utf8');
new vm.Script(html.match(/<script>([\s\S]*?)<\/script>/)[1]);
const plain = v => JSON.parse(JSON.stringify(v));

const nodes = Object.fromEntries(
  ['running', 'cliRunning', 'save', 'curChip', 'current', 'list'].map(id => [
    id,
    { innerHTML: '', lastElementChild: {}, className: '', title: '' },
  ]),
);
const ctx = {
  $: id => nodes[id],
  busy: false,
  refreshing: false,
  again: false,
  refreshGen: 0,
  hasLogin: false,
  naming: false,
  masked: false,
  lastSt: null,
  esc: s => String(s ?? ''),
  tip: s => s || '',
  pii: s => s || '',
  akey: s => s || '',
  icon: () => '',
  field: () => '',
  eye: () => '',
  hid: () => false,
  fmtTime: () => '',
  setNaming: () => {},
  toast: () => {},
};
vm.createContext(ctx);
vm.runInContext(html.slice(html.indexOf('function render(st)'), html.indexOf('async function refresh()')), ctx);
vm.runInContext(html.slice(html.indexOf('async function refresh()'), html.indexOf('// 用户操作结束后')), ctx);

const profile = { name: 'Saved account', summary: { email: 'test@example.com' }, active: false, saved_at: 1 };
const state = {
  profiles: [profile],
  current: null,
  active: null,
  desktop_running: false,
  cli_count: 0,
  locked_desktop: false,
  locked_cli: false,
  process_error: 'query failed',
  current_error: null,
  profile_errors: [],
};

ctx.render(state);
assert.equal(nodes.running.lastElementChild.textContent, '状态未知');
assert.equal(nodes.cliRunning.lastElementChild.textContent, '状态未知');
assert.equal(nodes.cliRunning.className, 'app-state');
assert.match(nodes.list.innerHTML, /data-sw="Saved account"/);
assert.match(nodes.list.innerHTML, /data-force-sw="Saved account"/);

ctx.render({ ...state, current: { email: 'manual@example.com' }, current_source: 'CLI token file' });
assert.match(nodes.curChip.innerHTML, /未保存的账号 manual@example.com/);
assert.match(nodes.current.innerHTML, /data-save-current/);
assert.match(nodes.current.innerHTML, /CLI token file/);

ctx.render({ ...state, process_error: null, desktop_running: false, cli_count: 0, current_error: 'credential unavailable' });
assert.match(nodes.current.innerHTML, /credential unavailable/);
assert.match(nodes.curChip.innerHTML, /状态未知/);
assert.match(nodes.list.innerHTML, /data-sw="Saved account"/);
assert.equal(nodes.running.lastElementChild.textContent, '桌面端 未运行');
assert.equal(nodes.cliRunning.lastElementChild.textContent, 'CLI 未运行');
assert.equal(nodes.cliRunning.className, 'app-state');

ctx.render({ ...state, process_error: null, desktop_running: true, cli_count: 3 });
assert.equal(nodes.running.lastElementChild.textContent, '桌面端 运行中');
assert.equal(nodes.running.className, 'app-state on');
assert.equal(nodes.cliRunning.lastElementChild.textContent, 'CLI ×3');
assert.equal(nodes.cliRunning.className, 'app-state on');

const lastList = nodes.list.innerHTML;
ctx.invoke = async () => { throw new Error('backend failed'); };
await ctx.refresh();
assert.equal(nodes.list.innerHTML, lastList);
assert.equal(nodes.running.lastElementChild.textContent, '状态未知');
assert.equal(nodes.cliRunning.lastElementChild.textContent, '状态未知');
console.log('Frontend regression passed: partial errors preserve saved accounts and failed refresh clears stale status.');

// 启动设置应以保存结果为准，失败时恢复开关，操作结束后恢复控件。
const launchNodes = Object.fromEntries(['debugMode', 'restartApp'].map(id => [id, { checked: false, disabled: true }]));
const calls = [];
const launchCtx = {
  $: id => launchNodes[id],
  busy: false,
  launchSettingsReady: false,
  lastSt: { desktop_running: false, cli_count: 0, process_error: null },
  toast: () => {},
  ask: async () => 'ok',
  settle: async () => {},
};
launchCtx.setBusy = value => { launchCtx.busy = value; };
launchCtx.invoke = async (name, args) => {
  calls.push({ name, args });
  return { debug_mode: true };
};
vm.createContext(launchCtx);
vm.runInContext(html.slice(html.indexOf('async function loadLaunchSettings()'), html.indexOf('const fmtTime =')), launchCtx);
await launchCtx.loadLaunchSettings();
assert.equal(launchNodes.debugMode.checked, true);
assert.equal(launchNodes.debugMode.disabled, false);

launchNodes.debugMode.checked = false;
launchCtx.invoke = async (name, args) => { calls.push({ name, args }); return { debug_mode: false }; };
await launchNodes.debugMode.onchange();
assert.equal(calls.at(-1).name, 'set_debug_mode');
assert.equal(calls.at(-1).args.enabled, false);
assert.equal(launchNodes.debugMode.checked, false);
assert.equal(launchCtx.busy, false);

launchNodes.debugMode.checked = true;
launchCtx.invoke = async () => { throw new Error('write failed'); };
await launchNodes.debugMode.onchange();
assert.equal(launchNodes.debugMode.checked, false);
assert.equal(launchCtx.busy, false);

launchCtx.lastSt = { desktop_running: true, cli_count: 0, process_error: null };
launchCtx.ask = async () => 'cancel';
launchCtx.invoke = async () => { throw new Error('cancelled restart must not invoke backend'); };
await launchNodes.restartApp.onclick();

let launchAskCount = 0;
launchCtx.lastSt = { desktop_running: false, cli_count: 0, process_error: null };
launchCtx.ask = async () => { launchAskCount++; return 'ok'; };
launchCtx.invoke = async (name) => { calls.push({ name }); return {}; };
await launchNodes.restartApp.onclick();
assert.equal(launchAskCount, 0);
assert.equal(calls.at(-1).name, 'restart_app');
console.log('Launch settings regression passed: persisted state, save rollback and restart cancellation.');

// 刷新只读取状态；切换与登录新账号按进程状态决策，取消不置 busy、不调用后端。
let switchCalls = [], notices = [], askRequests = [], busyHistory = [];
const switchNodes = { list: {}, current: {}, loginNew: {} };
let mockState = { desktop_running: false, cli_count: 0, process_error: null };
let askAnswer = 'keep';
const switchCtx = {
  $: id => switchNodes[id],
  busy: false,
  masked: false,
  lastSt: mockState,
  ask: async (opts) => { askRequests.push(opts); return askAnswer; },
  setBusy: (v) => { switchCtx.busy = v; busyHistory.push(v); },
  settle: async () => { switchCtx.busy = false; },
  setNaming: () => {},
  toast: (message, kind) => notices.push({ message, kind }),
  invoke: async (name, args) => {
    switchCalls.push({ name, args });
    if (name === 'get_state') return mockState;
    return { backup_name: '自动备份-test', restarted_desktop: mockState.desktop_running, closed_cli: args?.cliPolicy === 'close' ? mockState.cli_count : 0 };
  },
};
vm.createContext(switchCtx);
vm.runInContext(html.slice(html.indexOf('function planFor(st)'), html.indexOf("$('refresh').onclick =")), switchCtx);

// planFor 四个分支
assert.equal(switchCtx.planFor(null), 'unknown');
assert.equal(switchCtx.planFor({ process_error: 'boom', cli_count: 2, desktop_running: true }), 'unknown');
assert.equal(switchCtx.planFor({ cli_count: 1, desktop_running: true }), 'cli');
assert.equal(switchCtx.planFor({ cli_count: 0, desktop_running: true }), 'desktop');
assert.equal(switchCtx.planFor({ cli_count: 0, desktop_running: false }), 'direct');

const click = async (dataset, checked = 'false') => switchNodes.list.onclick({
  target: {
    closest: () => ({
      dataset,
      disabled: false,
      getAttribute: () => checked,
      classList: { add: () => {} },
    }),
  },
});

// direct 时零弹窗并传 cliPolicy='keep'
askRequests = []; switchCalls = []; notices = [];
mockState = { desktop_running: false, cli_count: 0, process_error: null };
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 0);
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'switch_profile', args: { name: 'Saved account', cliPolicy: 'keep', force: false } });
assert.match(notices.at(-1).message, /已备份/);

// desktop 时取消不 invoke，确认后传 'keep'
askRequests = []; switchCalls = []; busyHistory = [];
mockState = { desktop_running: true, cli_count: 0, process_error: null };
askAnswer = 'cancel';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 1);
assert.equal(switchCalls.some(c => c.name === 'switch_profile'), false);
assert.equal(switchCtx.busy, false);
assert.deepEqual(busyHistory, []);

askAnswer = 'keep';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 2);
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'switch_profile', args: { name: 'Saved account', cliPolicy: 'keep', force: false } });

// cli 时三个按钮分别得到 keep / close / null，取消时不 invoke 且 busy 没被置为 true
mockState = { desktop_running: false, cli_count: 2, process_error: null };
askAnswer = 'keep';
assert.equal(await switchCtx.chooseCliPolicy({ kind: 'switch', name: 'Saved account', force: false }, mockState), 'keep');
askAnswer = 'close';
assert.equal(await switchCtx.chooseCliPolicy({ kind: 'switch', name: 'Saved account', force: false }, mockState), 'close');
askAnswer = null;
assert.equal(await switchCtx.chooseCliPolicy({ kind: 'switch', name: 'Saved account', force: false }, mockState), null);

askRequests = []; switchCalls = []; busyHistory = [];
askAnswer = 'cancel';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 1);
assert.equal(askRequests[0].buttons.length, 3);
assert.equal(switchCalls.some(c => c.name === 'switch_profile'), false);
assert.equal(switchCtx.busy, false);
assert.deepEqual(busyHistory, []);

askAnswer = 'close';
await click({ sw: 'Saved account' });
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'switch_profile', args: { name: 'Saved account', cliPolicy: 'close', force: false } });

// 强制切换只弹一次
askRequests = []; switchCalls = [];
mockState = { desktop_running: true, cli_count: 2, process_error: null };
askAnswer = 'keep';
await click({ forceSw: 'Saved account' }, 'true');
assert.equal(askRequests.length, 1);
assert.equal(askRequests[0].title, '强制切换');
assert.equal(askRequests[0].buttons.length, 3);
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'switch_profile', args: { name: 'Saved account', cliPolicy: 'keep', force: true } });

// get_state 失败时退回 lastSt
askRequests = []; switchCalls = [];
switchCtx.lastSt = { desktop_running: true, cli_count: 0, process_error: null };
const prevInvoke = switchCtx.invoke;
switchCtx.invoke = async (name, args) => {
  if (name === 'get_state') throw new Error('get_state failed');
  return prevInvoke(name, args);
};
askAnswer = 'keep';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 1);
assert.equal(askRequests[0].buttons.length, 2);
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'switch_profile', args: { name: 'Saved account', cliPolicy: 'keep', force: false } });

// loginNew 在 direct 时仍确认一次，在 cli 取消时不 invoke
switchCtx.invoke = prevInvoke;
askRequests = []; switchCalls = []; busyHistory = [];
mockState = { desktop_running: false, cli_count: 0, process_error: null };
askAnswer = 'keep';
await switchNodes.loginNew.onclick();
assert.equal(askRequests.length, 1);
assert.equal(askRequests[0].buttons.length, 2);
assert.deepEqual(plain(switchCalls.at(-1)), { name: 'login_new', args: { cliPolicy: 'keep' } });

askRequests = []; switchCalls = []; busyHistory = [];
mockState = { desktop_running: false, cli_count: 1, process_error: null };
askAnswer = 'cancel';
await switchNodes.loginNew.onclick();
assert.equal(askRequests.length, 1);
assert.equal(switchCalls.some(c => c.name === 'login_new'), false);
assert.deepEqual(busyHistory, []);

const refreshCalls = [];
ctx.invoke = async (name) => { refreshCalls.push(name); return { ...state, current: { email: 'manual@example.com' } }; };
await ctx.refresh();
assert.deepEqual(refreshCalls, ['get_state']);
assert.match(nodes.curChip.innerHTML, /manual@example.com/);
console.log('Account regression passed: planFor branches, direct/desktop/cli/force flows, fallback to lastSt, and cancellation.');

// 1. 进程确认弹窗状态矩阵：锁定状态胶囊、planFor 六态、locked_desktop 拦截、locked_cli 隐藏关闭按钮、unknown 展示 process_error、loginNew 专属动词
ctx.render({ ...state, process_error: null, desktop_running: true, locked_desktop: true, cli_count: 2, locked_cli: true });
assert.equal(nodes.running.lastElementChild.textContent, '桌面端 已锁定');
assert.equal(nodes.running.className, 'app-state warn');
assert.match(nodes.running.title, /手动退出/);
assert.equal(nodes.cliRunning.lastElementChild.textContent, 'CLI ×2 已锁定');
assert.equal(nodes.cliRunning.className, 'app-state warn');
assert.match(nodes.cliRunning.title, /无法自动关闭/);

assert.equal(switchCtx.planFor({ process_error: null, locked_desktop: true, desktop_running: true, cli_count: 2, locked_cli: true }), 'locked_desktop');
assert.equal(switchCtx.planFor({ process_error: null, locked_desktop: false, locked_cli: true, cli_count: 2, desktop_running: true }), 'locked_cli');

// locked_desktop 拦截 switch、forceSwitch、loginNew，刷新重试后若已解锁则放行
askRequests = []; switchCalls = [];
let lockedStep = 0;
switchCtx.invoke = async (name, args) => {
  switchCalls.push({ name, args });
  if (name === 'get_state') {
    lockedStep++;
    return lockedStep === 1
      ? { desktop_running: true, locked_desktop: true, cli_count: 0, locked_cli: false, process_error: null }
      : { desktop_running: false, locked_desktop: false, cli_count: 0, locked_cli: false, process_error: null };
  }
  return { backup_name: '自动备份-test', restarted_desktop: false, closed_cli: 0 };
};
askAnswer = 'cancel';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 1);
assert.match(askRequests[0].title, /桌面端已锁定/);
assert.equal(askRequests[0].buttons.some(b => b.id === 'retry'), true);
assert.equal(switchCalls.some(c => c.name === 'switch_profile'), false);

askRequests = []; switchCalls = []; lockedStep = 0;
askAnswer = 'retry';
await click({ sw: 'Saved account' });
assert.equal(askRequests.length, 1);
assert.equal(switchCalls.some(c => c.name === 'switch_profile'), true);

// locked_desktop 拦截 restartApp
let restartAsk = null;
let restartSettleCount = 0;
launchCtx.busy = false;
launchCtx.lastSt = { desktop_running: true, locked_desktop: true, cli_count: 0, process_error: null };
launchCtx.ask = async (opts) => { restartAsk = opts; return 'retry'; };
launchCtx.settle = async () => { restartSettleCount++; };
launchCtx.invoke = async () => { throw new Error('locked desktop restart must not invoke backend'); };
await launchNodes.restartApp.onclick();
assert.match(restartAsk.body, /手动退出/);
assert.equal(restartSettleCount, 1);

// restartApp 在 process_error 时展示状态未知弹窗与错误详情
restartAsk = null;
launchCtx.lastSt = { desktop_running: false, locked_desktop: false, cli_count: 0, process_error: 'enum failed <tag>' };
launchCtx.ask = async (opts) => { restartAsk = opts; return 'cancel'; };
await launchNodes.restartApp.onclick();
assert.equal(restartAsk.title, '进程状态未知');
assert.match(restartAsk.body, /enum failed <tag>/);

// locked_cli 隐藏 close 按钮，仅保留 keep 与 cancel
switchCtx.invoke = prevInvoke;
askRequests = [];
mockState = { desktop_running: true, locked_desktop: false, cli_count: 2, locked_cli: true, process_error: null };
askAnswer = 'keep';
const lockedCliPolicy = await switchCtx.chooseCliPolicy({ kind: 'switch', name: 'Saved account', force: false }, mockState);
assert.equal(lockedCliPolicy, 'keep');
assert.equal(askRequests[0].buttons.some(b => b.id === 'close'), false);
assert.equal(askRequests[0].buttons.some(b => b.id === 'keep'), true);
assert.match(askRequests[0].body, /无法自动关闭/);

// unknown 展示专用状态未知弹窗并包含 process_error，不含“关闭所有 CLI”
askRequests = [];
mockState = { desktop_running: false, locked_desktop: false, cli_count: 0, locked_cli: false, process_error: 'wmi <denied>' };
askAnswer = 'cancel';
const unknownPolicy = await switchCtx.chooseCliPolicy({ kind: 'switch', name: 'Saved account', force: false }, mockState);
assert.equal(unknownPolicy, null);
assert.match(askRequests[0].title, /进程状态未知/);
assert.match(askRequests[0].body, /wmi <denied>/);
assert.equal(askRequests[0].buttons.some(b => /关闭/.test(b.label) && b.id === 'close'), false);

// ask() 对 process_error 中的 HTML 标记安全转义
const askNodes = Object.fromEntries(['ask', 'askTitle', 'askBody', 'askBtns'].map(id => [
  id,
  { textContent: '', innerHTML: '', hidden: true, querySelector: () => ({ focus: () => {} }) },
]));
const askCtx = {
  $: id => askNodes[id],
  esc: s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])),
  document: { addEventListener: () => {}, removeEventListener: () => {} },
};
vm.createContext(askCtx);
vm.runInContext(html.slice(html.indexOf('let askResolve = null'), html.indexOf('// 启动配置由后端保存')), askCtx);
const askPromise = askCtx.ask({ title: '进程状态未知', body: '错误：<img src=x onerror=alert(1)>', buttons: [{ id: 'cancel', label: '取消' }] });
assert.match(askNodes.askBody.innerHTML, /&lt;img src=x onerror=alert\(1\)&gt;/);
assert.doesNotMatch(askNodes.askBody.innerHTML, /<img/);
askCtx.closeAsk('cancel');
await askPromise;

// loginNew 所有弹窗分支使用登录新账号动词，不使用切换动词
for (const stCase of [
  { desktop_running: false, cli_count: 0, locked_desktop: false, locked_cli: false, process_error: null },
  { desktop_running: true, cli_count: 0, locked_desktop: false, locked_cli: false, process_error: null },
  { desktop_running: false, cli_count: 2, locked_desktop: false, locked_cli: false, process_error: null },
  { desktop_running: false, cli_count: 2, locked_desktop: false, locked_cli: true, process_error: null },
  { desktop_running: false, cli_count: 0, locked_desktop: false, locked_cli: false, process_error: 'boom' },
]) {
  askRequests = [];
  askAnswer = 'cancel';
  await switchCtx.chooseCliPolicy({ kind: 'loginNew' }, stCase);
  assert.equal(askRequests.length, 1);
  for (const b of askRequests[0].buttons) {
    assert.doesNotMatch(b.label, /切换/, `loginNew button should not say 切换: ${b.label}`);
  }
  assert.equal(askRequests[0].buttons.some(b => /登录新账号/.test(b.label)), true);
}
console.log('Process dialog matrix regression passed: locked pills, 6-state planFor, locked_desktop/locked_cli/unknown dialogs, and loginNew copy.');

// 2. 统一操作结果 Toast（保留摘要与 backup_name、隐私模式脱敏）、行内保存校验与 ADC 缺失警告
notices = [];
switchCtx.masked = false;
mockState = { desktop_running: true, cli_count: 2, locked_desktop: false, locked_cli: false, process_error: null };
switchCtx.invoke = async (name) => {
  if (name === 'get_state') return mockState;
  return { backup_name: '自动备份-alice', restarted_desktop: true, closed_cli: 0, warning: '仍有 2 个 CLI 会话未关闭' };
};
askAnswer = 'keep';
await click({ sw: 'WorkAcc' });
assert.equal(notices.at(-1).kind, 'warn');
assert.match(notices.at(-1).message, /已切换到「WorkAcc」/);
assert.match(notices.at(-1).message, /自动备份-alice/);
assert.match(notices.at(-1).message, /已重启桌面端/);
assert.match(notices.at(-1).message, /仍有 2 个 CLI 会话未关闭/);

notices = [];
switchCtx.masked = true;
await click({ sw: 'WorkAcc' });
assert.equal(notices.at(-1).kind, 'warn');
assert.doesNotMatch(notices.at(-1).message, /WorkAcc/);
assert.doesNotMatch(notices.at(-1).message, /自动备份-alice/);
assert.match(notices.at(-1).message, /已切换账号/);
assert.match(notices.at(-1).message, /当前登录已备份/);
assert.match(notices.at(-1).message, /仍有 2 个 CLI 会话未关闭/);

notices = [];
switchCtx.masked = false;
await switchNodes.loginNew.onclick();
assert.equal(notices.at(-1).kind, 'warn');
assert.match(notices.at(-1).message, /Antigravity 已重启/);
assert.match(notices.at(-1).message, /自动备份-alice/);
assert.match(notices.at(-1).message, /仍有 2 个 CLI 会话未关闭/);
switchCtx.invoke = prevInvoke;

// 行内保存校验与 saveAs ADC 警告
const makeClassList = () => {
  const s = new Set();
  return { add: c => s.add(c), remove: c => s.delete(c), has: c => s.has(c) };
};
const saveListeners = {};
const saveNodes = {
  save: {},
  adc: { checked: true },
  name: {
    value: '',
    hidden: false,
    focused: false,
    attrs: {},
    classList: makeClassList(),
    focus() { this.focused = true; },
    setAttribute(k, v) { this.attrs[k] = v; },
    removeAttribute(k) { delete this.attrs[k]; },
    addEventListener(ev, fn) { saveListeners[ev] = fn; },
  },
  nameHint: { textContent: '', hidden: true, classList: makeClassList() },
};
let saveInvocations = [], saveToasts = [];
const saveCtx = {
  $: id => saveNodes[id],
  busy: false,
  naming: true,
  masked: false,
  setBusy: v => { saveCtx.busy = v; },
  setNaming: v => { saveCtx.naming = v; },
  settle: async () => { saveCtx.busy = false; },
  toast: (message, kind) => saveToasts.push({ message, kind }),
  invoke: async (name, args) => {
    saveInvocations.push({ name, args });
    return { warning: '未找到 ADC 文件（%APPDATA%\\gcloud\\application_default_credentials.json），本次保存未包含 ADC 凭据' };
  },
};
vm.createContext(saveCtx);
vm.runInContext(html.slice(html.indexOf('const NAME_RULE_HINT ='), html.indexOf('function planFor(st)')), saveCtx);

assert.equal(saveCtx.validateProfileName('work-01'), '');
assert.notEqual(saveCtx.validateProfileName(''), '');
assert.notEqual(saveCtx.validateProfileName('user.name'), '');
assert.notEqual(saveCtx.validateProfileName(' leading'), '');
assert.notEqual(saveCtx.validateProfileName('trailing '), '');
assert.notEqual(saveCtx.validateProfileName('a'.repeat(51)), '');
assert.notEqual(saveCtx.validateProfileName('bad\x01name'), '');

saveNodes.name.value = 'user.name';
saveListeners.input();
assert.equal(saveNodes.name.classList.has('invalid'), true);
assert.equal(saveNodes.nameHint.classList.has('err'), true);
saveNodes.save.onclick();
assert.equal(saveInvocations.length, 0);

saveNodes.name.value = 'work-01';
saveListeners.input();
assert.equal(saveNodes.name.classList.has('invalid'), false);
assert.equal(saveNodes.nameHint.classList.has('err'), false);
await saveCtx.saveAs('work-01');
assert.equal(saveInvocations.length, 1);
assert.equal(saveToasts.at(-1).kind, 'warn');
assert.match(saveToasts.at(-1).message, /已保存档案「work-01」/);
assert.match(saveToasts.at(-1).message, /未找到 ADC 文件/);

saveCtx.masked = true;
await saveCtx.saveAs('work-01');
assert.equal(saveToasts.at(-1).kind, 'warn');
assert.doesNotMatch(saveToasts.at(-1).message, /work-01/);
assert.match(saveToasts.at(-1).message, /已保存档案/);
console.log('Toast & save validation regression passed: unified warning toasts, backup_name, inline validation, and ADC warning.');

// 3. 隐私模式脱敏：本地 current_source 脱敏、gemini:antigravity 保持可读、profile_errors 档案名与用户路径脱敏
const privacyToasts = [];
const privacyCtx = {
  ...ctx,
  masked: true,
  hid: () => true,
  pii: s => `<span class="pii">MASKED</span>`,
  tip: () => '•••',
  toast: (message, kind) => privacyToasts.push({ message, kind }),
};
vm.createContext(privacyCtx);
vm.runInContext(html.slice(html.indexOf('function render(st)'), html.indexOf('async function refresh()')), privacyCtx);

privacyCtx.render({
  ...state,
  process_error: null,
  current: { email: 'alice@example.com' },
  current_source: 'C:\\Users\\Alice\\.gemini\\jetski-standalone-oauth-token',
});
assert.doesNotMatch(nodes.current.innerHTML, /Alice/);
assert.match(nodes.current.innerHTML, /class="pii"/);

privacyCtx.render({
  ...state,
  process_error: null,
  current: { email: 'alice@example.com' },
  current_source: 'gemini:antigravity',
});
assert.match(nodes.current.innerHTML, /gemini:antigravity/);

privacyToasts.length = 0;
privacyCtx.render({
  ...state,
  process_error: '检查 C:\\Users\\Alice\\AppData\\Local\\Programs\\antigravity 失败',
  current_error: '无法读取 C:\\Users\\Alice\\.gemini\\jetski-standalone-oauth-token',
  profile_errors: ['档案「secret-work」读取失败: 档案损坏'],
});
assert.equal(privacyToasts.length, 1);
assert.doesNotMatch(privacyToasts[0].message, /secret-work/);
assert.doesNotMatch(privacyToasts[0].message, /Alice/);
assert.match(privacyToasts[0].message, /档案「已隐藏」读取失败/);
console.log('Privacy mode regression passed: local current_source, profile_errors, and user paths are redacted.');

// 4. 无边框窗口：bridge.js 暴露 isMaximized、最大化按钮图标/提示同步、.wincap z-index > .ask-mask
const bridgeJs = fs.readFileSync(new URL('../public/bridge.js', import.meta.url), 'utf8');
let isMaxFlag = false;
let toggleCount = 0;
const bridgeWin = {
  window: {},
};
bridgeWin.window = bridgeWin;
bridgeWin.mygo = {
  call: async () => ({}),
  window: {
    minimize: async () => {},
    toggleMaximize: async () => { toggleCount++; isMaxFlag = !isMaxFlag; },
    isMaximized: async () => isMaxFlag,
    close: async () => {},
  },
};
vm.createContext(bridgeWin);
vm.runInContext(bridgeJs, bridgeWin);
assert.equal(typeof bridgeWin.__TAURI__.window.getCurrentWindow().isMaximized, 'function');
assert.equal(await bridgeWin.__TAURI__.window.getCurrentWindow().isMaximized(), false);

const maxBtn = { textContent: '\uE922', title: '最大化', attrs: { 'aria-label': '最大化' }, setAttribute(k, v) { this.attrs[k] = v; } };
const wincapNode = {};
const resizeHandlers = [];
const capCtx = {
  T: bridgeWin.__TAURI__,
  $: id => (id === 'wincap' ? wincapNode : null),
  document: { querySelector: sel => (sel === '#wincap button[data-cap="max"]' ? maxBtn : null) },
  window: { addEventListener: (ev, fn) => { if (ev === 'resize') resizeHandlers.push(fn); } },
};
vm.createContext(capCtx);
vm.runInContext(html.slice(html.indexOf('// 窗口按钮'), html.indexOf('// 设置项记住上次选择')), capCtx);
await new Promise(r => setImmediate(r));
assert.equal(maxBtn.textContent, '\uE922');
assert.equal(maxBtn.title, '最大化');
assert.equal(maxBtn.attrs['aria-label'], '最大化');

await wincapNode.onclick({ target: { closest: () => ({ dataset: { cap: 'max' } }) } });
assert.equal(toggleCount, 1);
assert.equal(maxBtn.textContent, '\uE923');
assert.equal(maxBtn.title, '还原');
assert.equal(maxBtn.attrs['aria-label'], '还原');

isMaxFlag = false;
resizeHandlers.forEach(fn => fn());
await new Promise(r => setImmediate(r));
assert.equal(maxBtn.textContent, '\uE922');
assert.equal(maxBtn.title, '最大化');

// 纯浏览器环境（无 window.mygo）忽略异常
bridgeWin.mygo = undefined;
await capCtx.syncMaximizeButton();
assert.equal(maxBtn.textContent, '\uE922');

const wincapZ = Number(html.match(/\.wincap\s*\{[^}]*z-index:\s*(\d+)/)[1]);
const askMaskZ = Number(html.match(/\.ask-mask\s*\{[^}]*z-index:\s*(\d+)/)[1]);
assert.ok(wincapZ > askMaskZ, `expected .wincap z-index (${wincapZ}) > .ask-mask z-index (${askMaskZ})`);
console.log('Frameless window regression passed: isMaximized bridge, glyph sync, browser fallback, and wincap z-index.');
