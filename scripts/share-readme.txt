AGY Switch —— Antigravity 多账号一键切换

在 Antigravity（Google 的桌面版 AI 编辑器）里存好几个账号，点一下就换，不用反复登出登入。
只改你自己电脑上的登录凭据，不联网、不上传任何东西。

【准备】
- Windows 10/11，已安装 Antigravity 桌面版。
- 新建一个只放它的文件夹（例如 D:\Tools\agy-switch），把 agy-switch.exe 放进去再双击。
  不要在压缩包里直接运行，也别直接放在“下载”文件夹里运行。
- 程序没有数字签名，第一次打开可能提示“Windows 已保护你的电脑”：点「更多信息」→「仍要运行」。
  如果提示的是“智能应用控制已阻止”，就没有“仍要运行”可点，这台电脑目前运行不了它。
- 正常双击即可，不要右键“以管理员身份运行”。
- 提示“低完整性级别”：将 ZIP 解压到新文件夹后再运行。
- 提示 WebView2“缓存仍被占用”：完全退出工具后重开；仍失败可重启 Windows。
- 确实未安装 Microsoft Edge WebView2 Runtime 时，再从微软官网安装。

【第一次用】
1. 在 Antigravity 里正常登录账号 A。
2. 打开 AGY Switch，点底部「保存当前」，起个名字（比如“A”），回车。
3. 点「登录新账号」：它会先自动备份当前账号、清掉本机登录凭据，再把 Antigravity 桌面端打开到登录页。
4. 在 Antigravity 里登录账号 B，回到 AGY Switch，点「保存当前」存成“B”。
5. 以后点某个账号右边的开关就能切过去：
   - 桌面端和 agy CLI 都没开时，直接完成切换，不会把桌面端拉起来；
   - 桌面端开着时，确认后会自动关闭并重新打开桌面端；
   - 有 agy CLI 在运行（或状态未知）时，会弹窗让你选「不关闭 CLI，直接切换」或「关闭 CLI 会话并切换」。

【注意】
- 换号请用「登录新账号」，不要在 Antigravity 里点“退出登录”：那会在服务器上注销，已保存的档案可能随之失效。
- 切换和「登录新账号」都会先询问（两者都未运行时切换零弹窗）；选择保留正在运行的 agy CLI 时，新开的会话会直接用新账号，但未关闭的旧 CLI 会话刷新凭据时可能写回旧账号。
- 原「设置」里的“切换时自动关闭并重启 Antigravity”开关已取消，改为按实际进程状态自动处理。
- 当前登录还没保存成档案时，直接切换或点「登录新账号」都会自动另建“自动备份-邮箱前缀”档案。
- 当前凭据无法读取或备份失败，可点目标账号的「强制切换」；它会忽略这些失败并覆盖当前凭据，无法备份时会提示。进程和 ADC 冲突仍需先处理。
- 在 CLI 手动登录后，刷新会识别实际凭据；启动和定时刷新不会自动切回上次账号。旧桌面端或 CLI 会话需退出后重开，避免回写旧账号凭据。
- 「设置」里的“保存时包含 ADC 文件”只有在 Antigravity 用 ADC（gcloud 应用默认凭据）登录时才需要打开；
  打开后每次切换都会改写 %APPDATA%\gcloud\application_default_credentials.json。
- Antigravity 开着 ADC 登录时，「登录新账号」和切到不含 ADC 的档案都会被拒绝，因为启动时 ADC 会自动登录回去。
- 想截图给别人看时，点右上方「隐藏账号」，邮箱、档案名和 GCP 项目会被模糊。
- 「设置」里可开启“以调试模式启动 Antigravity”，仅允许本机连接；点“启动 / 重启”立即应用（仅重启桌面端，不影响 agy CLI），之后切换账号也会沿用该设置。

【出问题时】
- 一直提示“最新登录来源 中的登录凭据不是有效 JSON”：关掉 Antigravity，删除
  %USERPROFILE%\.gemini\jetski-standalone-oauth-token 这个文件，再重新打开工具。
- 提示“检测到以管理员身份运行的 Antigravity”：手动完全退出 Antigravity（包括托盘图标）再试。
- 打不开时，错误会写在 %LOCALAPPDATA%\agy-switch\startup.log。

【数据放在哪】
- 档案用 Windows 自带的 DPAPI 加密，存在 %LOCALAPPDATA%\agy-switch\profiles，只有你这个 Windows 账户能解开，拷到别的电脑上也用不了。
- 不想用了：删掉 agy-switch.exe 和 %LOCALAPPDATA%\agy-switch 文件夹即可，Antigravity 本身不受影响。
