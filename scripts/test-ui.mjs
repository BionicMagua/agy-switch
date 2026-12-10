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
