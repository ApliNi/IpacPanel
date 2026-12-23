import { applyWebTitle, mainModalOverlay, state } from '../ui.js';
import { abortControllerUpdateUpload, completeControllerUpdateUpload, initControllerUpdateUpload, uploadControllerUpdateChunk } from '../api/controllerUpdate.js';
import { clearTimer, closeAnimatedModal, delay, formatFileSize, getUploadErrorText, openAnimatedModal, withActionsDisabled } from '../utils/utils.js';
import { fetchSettings, restartController, stopDaemon, updateSettings } from '../api/settings.js';
import { InputValidation } from '../utils/inputValidation.js';
import { getWebUiCtrlCConfirm, setWebUiCtrlCConfirm } from '../utils/webUiSettings.js';
import { showAlert, showConfirm } from './dialog.js';
import { bootUserManageTab, USER_SCOPE_TEXT_MAX_LENGTH } from './userManageTab.js';

const UPDATE_UPLOAD_CHUNK_SIZE = 9 * 1024 * 1024;
const UPDATE_UPLOAD_CONCURRENCY = 4;
const UPDATE_UPLOAD_RETRY_COUNT = 7;
const UPDATE_UPLOAD_RETRY_DELAY_MS = 500;

mainModalOverlay.insertAdjacentHTML('beforeend', /*html*/`
	<div id="panelSettingsModal" class="modal-overlay">
		<div class="modal-card panel-settings-modal-card">
			<div class="modal-header">
				<span class="modal-title">SETTINGS</span>
				<button id="panelSettingsClose" class="modal-close" type="button">×</button>
			</div>
			<div class="modal-form panel-settings-form">
				<div class="filter-group panel-settings-main-tabs">
					<button id="panelSettingsMainTabConfig" class="filter-btn active" type="button" data-page="config">CONFIG</button>
					<button id="panelSettingsMainTabWebUi" class="filter-btn" type="button" data-page="web-ui">WEB UI</button>
					<button id="panelSettingsMainTabUser" class="filter-btn" type="button" data-page="user">USER</button>
					<button id="panelSettingsMainTabUpload" class="filter-btn" type="button" data-page="upload">UPDATE</button>
					<button id="panelSettingsMainTabDebug" class="filter-btn" type="button" data-page="debug">DEBUG</button>
				</div>
				<div id="panelSettingsConfigTabs" class="filter-group filter-group-v2">
					<button id="panelSettingsConfigTabOptions" class="filter-btn active" type="button" data-page="options">OPTIONS</button>
					<button id="panelSettingsConfigTabMetrics" class="filter-btn" type="button" data-page="metrics">METRICS</button>
					<button id="panelSettingsConfigTabWeb" class="filter-btn" type="button" data-page="web">WEB</button>
					<button id="panelSettingsConfigTabPow" class="filter-btn" type="button" data-page="pow">POW</button>
				</div>
				<div id="panelSettingsUserTabs" class="filter-group filter-group-v2 hidden">
					<button id="panelSettingsUserTabMe" class="filter-btn active" type="button" data-page="me">ME</button>
					<button id="panelSettingsUserTabUsers" class="filter-btn" type="button" data-page="users">USERS</button>
					<button id="panelSettingsUserTabEdit" class="filter-btn" type="button" data-page="edit">EDIT</button>
				</div>
				<form id="panelSettingsOptionsPage" class="panel-settings-page modal-card-loading-content active" novalidate>
					<div class="field-group">
						<span>web_title</span>
						<div class="file-action-static instance-advanced-note">
							面板和浏览器标签页标题
						</div>
						<input id="panelSettingsWebTitle" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.webTitle}" placeholder="IpacPanel">
					</div>
					<div class="field-group">
						<span>listen</span>
						<div class="file-action-static instance-advanced-note">
							监听地址, 如 127.0.0.1:25555
						</div>
						<input id="panelSettingsListen" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.listen}" placeholder=" 127.0.0.1:25555">
					</div>
					<div class="field-group">
						<span>history_size</span>
						<div class="file-action-static instance-advanced-note">
							终端历史大小, 单位 KB, 范围 2-65536
						</div>
						<input id="panelSettingsHistorySize" type="number" min="2" max="65536" step="1" autocomplete="off" placeholder=" 27 KB">
					</div>
					<div class="field-group">
						<span>auto_start_interval</span>
						<div class="file-action-static instance-advanced-note">
							自动启动实例间隔, 单位毫秒
						</div>
						<input id="panelSettingsAutoStartInterval" type="number" min="0" max="86400000" step="1" autocomplete="off" placeholder=" 200 ms">
					</div>
					<div class="field-group">
						<span>auto_restart_interval</span>
						<div class="file-action-static instance-advanced-note">
							自动重启等待时间, 单位毫秒, 可被实例覆盖
						</div>
						<input id="panelSettingsAutoRestartInterval" type="number" min="0" max="86400000" step="1" autocomplete="off" placeholder=" 1000 ms">
					</div>
					<div class="field-group">
						<span>instance_update_staging_dir</span>
						<div class="file-action-static instance-advanced-note">
							启动前覆盖到实例目录的更新目录名
						</div>
						<input id="panelSettingsInstanceUpdateStagingDir" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.instanceUpdateStagingDir}" placeholder=" !InstanceUpdate">
					</div>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsInstanceUpdateAutoCreate" type="checkbox" autocomplete="off">
							<span>instance_update_auto_create</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							创建实例时自动创建更新目录
						</div>
					</div>
					<div class="field-group">
						<span>task_timezone</span>
						<div class="file-action-static instance-advanced-note">
							计划任务时区, 留空使用系统时区
						</div>
						<input id="panelSettingsTaskTimezone" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.taskTimezone}" placeholder=" Asia/Shanghai">
					</div>
					<div class="field-group">
						<span>trusted_proxy_ips</span>
						<div class="file-action-static instance-advanced-note">
							每行一个可信代理 IP, 仅代理可控时填写
						</div>
						<textarea id="panelSettingsTrustedProxyIps" rows="4" spellcheck="false" autocomplete="off" maxlength="${InputValidation.settings.limits.trustedProxyIpsCount * (InputValidation.settings.limits.trustedProxyIp + 1)}" placeholder=" 127.0.0.1"></textarea>
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsSave" class="btn btn-start" type="submit">SAVE</button>
						</div>
					</div>
				</form>
				<form id="panelSettingsMetricsPage" class="panel-settings-page modal-card-loading-content" novalidate>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsMetricsEnabled" type="checkbox" autocomplete="off">
							<span>metrics.enabled</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							启用仪表板并采集性能数据
						</div>
					</div>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsMetricsPublicDashboard" type="checkbox" autocomplete="off">
							<span>metrics.public_dashboard</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							允许未登录访问仪表板
						</div>
					</div>
					<div class="field-group">
						<span>metrics.storage_mode</span>
						<div class="file-action-static instance-advanced-note">
							memory 仅内存, sqlite 持久化
						</div>
						<div class="select-wrapper">
							<select id="panelSettingsMetricsStorageMode" autocomplete="off">
								<option value="memory">MEMORY</option>
								<option value="sqlite">SQLITE</option>
							</select>
						</div>
					</div>
					<div id="panelSettingsMetricsMemoryGroup" class="field-group">
						<span>metrics.memory_max_min</span>
						<div class="file-action-static instance-advanced-note">
							memory 模式最长保留时间, 单位分钟
						</div>
						<input id="panelSettingsMetricsMemoryMaxMin" type="number" min="1" max="10080" step="1" autocomplete="off" placeholder=" 30 min">
					</div>
					<div id="panelSettingsMetricsSqliteGroup" class="field-group hidden">
						<span>metrics.sqlite_max_day</span>
						<div class="file-action-static instance-advanced-note">
							超过该天数的数据会被删除, 0 不清理
						</div>
						<input id="panelSettingsMetricsSqliteMaxDay" type="number" min="0" max="36500" step="1" autocomplete="off" placeholder=" 7 day">
						<span>metrics.sqlite_compact_after_day</span>
						<div class="file-action-static instance-advanced-note">
							超过该天数的数据会降采样压缩, 0 不压缩
						</div>
						<input id="panelSettingsMetricsSqliteCompactAfterDay" type="number" min="0" max="36500" step="1" autocomplete="off" placeholder=" 2 day">
					</div>
					<div class="field-group">
						<span>metrics.disk_device_filter</span>
						<div class="file-action-static instance-advanced-note">
							每行一个磁盘名, ! 开头排除, 忽略大小写
						</div>
						<textarea id="panelSettingsMetricsDiskDeviceFilter" rows="5" spellcheck="false" autocomplete="off"></textarea>
					</div>
					<div class="field-group">
						<span>metrics.network_device_filter</span>
						<div class="file-action-static instance-advanced-note">
							每行一个网卡名, ! 开头排除, 忽略大小写
						</div>
						<textarea id="panelSettingsMetricsNetworkDeviceFilter" rows="5" spellcheck="false" autocomplete="off"></textarea>
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsMetricsStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsMetricsCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsMetricsSave" class="btn btn-start" type="submit">SAVE</button>
						</div>
					</div>
				</form>
				<form id="panelSettingsWebPage" class="panel-settings-page modal-card-loading-content" novalidate>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsWebEnableHttps" type="checkbox" autocomplete="off">
							<span>web.enable_https</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							启用 HTTPS, 需配置公钥和私钥
						</div>
					</div>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsWebForceHttps" type="checkbox" autocomplete="off">
							<span>web.force_https</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							强制跳转 HTTPS
						</div>
					</div>
					<div class="field-group">
						<span>web.private_key_path</span>
						<div class="file-action-static instance-advanced-note">
							HTTPS 私钥文件路径
						</div>
						<input id="panelSettingsWebPrivateKeyPath" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.webPrivateKeyPath}" placeholder=" ./data/cert/key">
					</div>
					<div class="field-group">
						<span>web.public_key_path</span>
						<div class="file-action-static instance-advanced-note">
							HTTPS 公钥证书路径
						</div>
						<input id="panelSettingsWebPublicKeyPath" type="text" autocomplete="off" maxlength="${InputValidation.settings.limits.webPublicKeyPath}" placeholder=" ./data/cert/pem">
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsWebStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsWebCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsWebSave" class="btn btn-start" type="submit">SAVE</button>
						</div>
					</div>
				</form>
				<form id="panelSettingsPowPage" class="panel-settings-page modal-card-loading-content" novalidate>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsPowEnabled" type="checkbox" autocomplete="off">
							<span>pow.enabled</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							登录时启用 POW 验证, 增加暴力破解成本
						</div>
					</div>
					<div class="field-group">
						<span>pow.steps</span>
						<div class="file-action-static instance-advanced-note">
							顺序平方次数 (100000-5000000), 过低会削弱防护
						</div>
						<input id="panelSettingsPowSteps" type="number" min="100000" max="5000000" step="10000" autocomplete="off" placeholder=" 1250000">
					</div>
					<div class="field-group">
						<span>pow.timestamp_max_skew</span>
						<div class="file-action-static instance-advanced-note">
							时间戳有效窗口, 单位秒 (10-300)
						</div>
						<input id="panelSettingsPowTimestampMaxSkew" type="number" min="10" max="300" step="1" autocomplete="off" placeholder=" 60 s">
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsPowStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsPowCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsPowSave" class="btn btn-start" type="submit">SAVE</button>
						</div>
					</div>
				</form>
				<div id="panelSettingsDebugPage" class="panel-settings-page modal-card-loading-content">
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsDebugEnabled" type="checkbox" autocomplete="off">
							<span>debug</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							输出 IPC 调试日志, 可能影响性能
						</div>
					</div>
					<div class="field-group">
						<span>CONTROLLER</span>
						<button id="panelSettingsRestartController" class="btn" type="button">RESTART CONTROLLER</button>
					</div>
					<div class="field-group">
						<span>DAEMON</span>
						<button id="panelSettingsStopDaemon" class="btn" type="button">STOP DAEMON</button>
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsDebugStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsDebugCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsDebugSave" class="btn btn-start" type="button">SAVE</button>
						</div>
					</div>
				</div>
				<form id="panelSettingsWebUiPage" class="panel-settings-page" novalidate>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="panelSettingsWebUiCtrlCConfirm" type="checkbox" autocomplete="off">
							<span>terminal.ctrl_c_confirm</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							未选中文本时, 按下 Ctrl+C 需确认后再发送中断信号 (仅保存于当前浏览器)
						</div>
					</div>
					<div class="modal-actions modal-actions-split">
						<span id="panelSettingsWebUiStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="panelSettingsWebUiCancel" class="btn" type="button">CANCEL</button>
							<button id="panelSettingsWebUiSave" class="btn btn-start" type="submit">SAVE</button>
						</div>
					</div>
				</form>
				<div id="panelSettingsUploadPage" class="panel-settings-page">
					<div class="controller-update-body">
						<div class="field-group">
							<button id="controllerUpdateDropzone" class="file-upload-dropzone compact" type="button">
								<span class="file-upload-title">DROP RELEASE HERE</span>
								<span class="file-upload-subtitle">Expected: IpacPanel-[platform]-[architecture].zip</span>
							</button>
							<input id="controllerUpdateFileInput" class="hidden" type="file" accept=".zip" autocomplete="off">
						</div>
					<div class="field-group field-group-dynamic-label">
						<label class="checkbox-group instance-advanced-toggle">
							<input id="controllerUpdateReplaceMode" type="checkbox" autocomplete="off">
							<span>同时更新守护进程且不重启</span>
						</label>
						<div class="file-action-static instance-advanced-note">
							跳过版本校验, 同时替换守护进程且不重启管理进程
						</div>
					</div>
						<div id="controllerUpdateProgressWrap" class="file-upload-item hidden">
							<div class="file-upload-item-head">
								<span id="controllerUpdateFileName" class="file-upload-item-name"></span>
								<span id="controllerUpdatePercent" class="file-upload-subtitle">0%</span>
							</div>
							<div class="file-upload-item-meta">
								<span id="controllerUpdateLoaded">0 B / 0 B</span>
								<span id="controllerUpdateStatus">WAITING</span>
							</div>
							<div class="file-upload-progress"><span id="controllerUpdateProgress" class="progress-fill-zero"></span></div>
							<div id="controllerUpdateError" class="file-upload-error hidden"></div>
						</div>
					</div>
					<div id="controllerUpdateActions" class="modal-actions modal-actions-split">
						<span id="controllerUpdateActionStatus" aria-live="polite"></span>
						<div class="modal-actions-group">
							<button id="controllerUpdateCancel" class="btn" type="button">CANCEL</button>
							<button id="controllerUpdateApply" class="btn btn-start" type="button">UPDATE</button>
						</div>
					</div>
					</div>
				<form id="userManagePageMe" class="user-manage-page user-manage-page-me modal-card-loading-content" novalidate>
					<div class="field-group">
						<span>user</span>
						<div class="file-action-static instance-advanced-note">
							登录用户名, 需唯一
						</div>
						<input id="userManageMeName" type="text" maxlength="32" autocomplete="off">
					</div>
					<div class="user-manage-pass-row">
						<div class="field-group user-manage-pass-field">
							<span>pass</span>
							<div class="file-action-static instance-advanced-note">
								新密码, 留空不修改, 修改后需重新登录
							</div>
							<input id="userManageMePass" type="password" maxlength="4096" autocomplete="new-password" placeholder=" Empty to keep">
						</div>
						<div class="field-group user-manage-pass-confirm">
							<span>pass (confirm)</span>
							<div class="file-action-static instance-advanced-note">
								再次输入新密码
							</div>
							<input id="userManageMePass2" type="password" maxlength="4096" autocomplete="new-password" placeholder=" Repeat password">
						</div>
					</div>
					<div id="userManageMeActions" class="modal-actions">
						<span id="userManageMeStatus" aria-live="polite"></span>
						<button class="btn" type="button" id="userManageResetToken">RESET TOKEN</button>
						<button class="btn" type="button" id="userManageLogout">LOGOUT</button>
						<span class="controls-divider" aria-hidden="true">|</span>
						<button class="btn" type="button" id="userManageCancel">CLOSE</button>
						<button class="btn btn-start" type="submit" id="userManageMeSave">SAVE</button>
					</div>
				</form>
				<div id="userManagePageUsers" class="user-manage-page modal-card-loading-content">
					<div class="field-group">
						<div id="userManageList" class="user-manage-list"></div>
					</div>
					<div id="userManageActions" class="modal-actions">
						<button class="btn" type="button" id="userManageCancel2">CLOSE</button>
					</div>
				</div>
				<form id="userManagePageEdit" class="user-manage-page user-manage-page-edit modal-card-loading-content" novalidate>
					<div class="field-group">
						<span>user (select)</span>
						<div class="file-action-static instance-advanced-note">
							选择要编辑的用户
						</div>
						<div class="select-wrapper"><select id="userManageEditSelect" autocomplete="off"></select></div>
					</div>
					<div class="user-manage-user-pass-row">
						<div class="field-group">
							<span>user</span>
							<div class="file-action-static instance-advanced-note">
								登录用户名, 需唯一
							</div>
							<input id="userManageEditName" type="text" maxlength="32" autocomplete="off">
						</div>
						<div class="field-group">
							<span>pass</span>
							<div class="file-action-static instance-advanced-note">
								新密码, 留空不修改
							</div>
							<input id="userManageEditPass" type="password" maxlength="4096" autocomplete="new-password" placeholder=" Empty to keep">
						</div>
					</div>
					<div class="field-group">
						<span>perm</span>
						<div class="file-action-static instance-advanced-note">
							[7] ADMIN 管理员, [2] USER 普通用户, [0] DISABLE 禁用
						</div>
						<div class="select-wrapper"><select id="userManageEditPerm" autocomplete="off"></select></div>
					</div>
					<div class="field-group field-group-dynamic-label">
						<span>allow_groups</span>
						<div class="file-action-static instance-advanced-note">
							每行一个分组名, 仅普通用户生效
						</div>
						<div class="user-manage-scope-row">
							<div class="select-wrapper">
								<select id="userManageEditGroupAdd" autocomplete="off"></select>
							</div>
							<button id="userManageEditGroupAddBtn" class="btn" type="button">ADD</button>
						</div>
						<textarea id="userManageEditGroups" rows="3" maxlength="${USER_SCOPE_TEXT_MAX_LENGTH}" placeholder=" one per line"></textarea>
					</div>
					<div class="field-group field-group-dynamic-label">
						<span>allow_instances</span>
						<div class="file-action-static instance-advanced-note">
							每行一个实例名, 仅普通用户生效
						</div>
						<div class="user-manage-scope-row">
							<div class="select-wrapper">
								<select id="userManageEditInstanceAdd" autocomplete="off"></select>
							</div>
							<button id="userManageEditInstanceAddBtn" class="btn" type="button">ADD</button>
						</div>
						<textarea id="userManageEditInstances" rows="4" maxlength="${USER_SCOPE_TEXT_MAX_LENGTH}" placeholder=" one per line"></textarea>
					</div>
					<div id="userManageEditActions" class="modal-actions">
						<span id="userManageEditStatus" aria-live="polite"></span>
						<button class="btn" type="button" id="userManageEditDelete">DELETE</button>
						<span class="controls-divider" aria-hidden="true">|</span>
						<button class="btn" type="button" id="userManageEditClose">CLOSE</button>
						<button class="btn btn-start" type="submit" id="userManageEditSave">SAVE</button>
					</div>
				</form>
			</div>
		</div>
	</div>
`);

const dom = {
	modal: document.getElementById('panelSettingsModal'),
	card: document.querySelector('#panelSettingsModal .panel-settings-modal-card'),
	close: document.getElementById('panelSettingsClose'),
	configMainTab: document.getElementById('panelSettingsMainTabConfig'),
	webUiMainTab: document.getElementById('panelSettingsMainTabWebUi'),
	userMainTab: document.getElementById('panelSettingsMainTabUser'),
	uploadMainTab: document.getElementById('panelSettingsMainTabUpload'),
	debugMainTab: document.getElementById('panelSettingsMainTabDebug'),
	configTabs: document.getElementById('panelSettingsConfigTabs'),
	userTabs: document.getElementById('panelSettingsUserTabs'),
	userTabMe: document.getElementById('panelSettingsUserTabMe'),
	userTabUsers: document.getElementById('panelSettingsUserTabUsers'),
	userTabEdit: document.getElementById('panelSettingsUserTabEdit'),
	optionsConfigTab: document.getElementById('panelSettingsConfigTabOptions'),
	metricsConfigTab: document.getElementById('panelSettingsConfigTabMetrics'),
	webConfigTab: document.getElementById('panelSettingsConfigTabWeb'),
	powConfigTab: document.getElementById('panelSettingsConfigTabPow'),
	optionsPage: document.getElementById('panelSettingsOptionsPage'),
	metricsPage: document.getElementById('panelSettingsMetricsPage'),
	webPage: document.getElementById('panelSettingsWebPage'),
	powPage: document.getElementById('panelSettingsPowPage'),
	debugPage: document.getElementById('panelSettingsDebugPage'),
	webUiPage: document.getElementById('panelSettingsWebUiPage'),
	webUiCtrlCConfirm: document.getElementById('panelSettingsWebUiCtrlCConfirm'),
	webUiCancel: document.getElementById('panelSettingsWebUiCancel'),
	webUiStatus: document.getElementById('panelSettingsWebUiStatus'),
	uploadPage: document.getElementById('panelSettingsUploadPage'),
	userPageMe: document.getElementById('userManagePageMe'),
	userPageUsers: document.getElementById('userManagePageUsers'),
	userPageEdit: document.getElementById('userManagePageEdit'),
	webTitle: document.getElementById('panelSettingsWebTitle'),
	listen: document.getElementById('panelSettingsListen'),
	webEnableHttps: document.getElementById('panelSettingsWebEnableHttps'),
	webForceHttps: document.getElementById('panelSettingsWebForceHttps'),
	webPrivateKeyPath: document.getElementById('panelSettingsWebPrivateKeyPath'),
	webPublicKeyPath: document.getElementById('panelSettingsWebPublicKeyPath'),
	historySize: document.getElementById('panelSettingsHistorySize'),
	autoStartInterval: document.getElementById('panelSettingsAutoStartInterval'),
	autoRestartInterval: document.getElementById('panelSettingsAutoRestartInterval'),
	instanceUpdateStagingDir: document.getElementById('panelSettingsInstanceUpdateStagingDir'),
	instanceUpdateAutoCreate: document.getElementById('panelSettingsInstanceUpdateAutoCreate'),
	taskTimezone: document.getElementById('panelSettingsTaskTimezone'),
	trustedProxyIps: document.getElementById('panelSettingsTrustedProxyIps'),
	metricsEnabled: document.getElementById('panelSettingsMetricsEnabled'),
	metricsPublicDashboard: document.getElementById('panelSettingsMetricsPublicDashboard'),
	metricsMemoryMaxMin: document.getElementById('panelSettingsMetricsMemoryMaxMin'),
	metricsMemoryGroup: document.getElementById('panelSettingsMetricsMemoryGroup'),
	metricsStorageMode: document.getElementById('panelSettingsMetricsStorageMode'),
	metricsSqliteMaxDay: document.getElementById('panelSettingsMetricsSqliteMaxDay'),
	metricsSqliteCompactAfterDay: document.getElementById('panelSettingsMetricsSqliteCompactAfterDay'),
	metricsSqliteGroup: document.getElementById('panelSettingsMetricsSqliteGroup'),
	metricsDiskDeviceFilter: document.getElementById('panelSettingsMetricsDiskDeviceFilter'),
	metricsNetworkDeviceFilter: document.getElementById('panelSettingsMetricsNetworkDeviceFilter'),
	metricsCancel: document.getElementById('panelSettingsMetricsCancel'),
	metricsStatus: document.getElementById('panelSettingsMetricsStatus'),
	metricsSave: document.getElementById('panelSettingsMetricsSave'),
	webCancel: document.getElementById('panelSettingsWebCancel'),
	webStatus: document.getElementById('panelSettingsWebStatus'),
	webSave: document.getElementById('panelSettingsWebSave'),
	powEnabled: document.getElementById('panelSettingsPowEnabled'),
	powSteps: document.getElementById('panelSettingsPowSteps'),
	powTimestampMaxSkew: document.getElementById('panelSettingsPowTimestampMaxSkew'),
	powCancel: document.getElementById('panelSettingsPowCancel'),
	powStatus: document.getElementById('panelSettingsPowStatus'),
	debugEnabled: document.getElementById('panelSettingsDebugEnabled'),
	debugCancel: document.getElementById('panelSettingsDebugCancel'),
	debugSave: document.getElementById('panelSettingsDebugSave'),
	restartController: document.getElementById('panelSettingsRestartController'),
	stopDaemon: document.getElementById('panelSettingsStopDaemon'),
	settingsCancel: document.getElementById('panelSettingsCancel'),
	settingsSave: document.getElementById('panelSettingsSave'),
	settingsStatus: document.getElementById('panelSettingsStatus'),
	powSave: document.getElementById('panelSettingsPowSave'),
	debugStatus: document.getElementById('panelSettingsDebugStatus'),
	dropzone: document.getElementById('controllerUpdateDropzone'),
	fileInput: document.getElementById('controllerUpdateFileInput'),
	replaceMode: document.getElementById('controllerUpdateReplaceMode'),
	progressWrap: document.getElementById('controllerUpdateProgressWrap'),
	fileName: document.getElementById('controllerUpdateFileName'),
	percent: document.getElementById('controllerUpdatePercent'),
	loaded: document.getElementById('controllerUpdateLoaded'),
	status: document.getElementById('controllerUpdateStatus'),
	progress: document.getElementById('controllerUpdateProgress'),
	error: document.getElementById('controllerUpdateError'),
	actionStatus: document.getElementById('controllerUpdateActionStatus'),
	cancel: document.getElementById('controllerUpdateCancel'),
	apply: document.getElementById('controllerUpdateApply'),
};

let userTab = null;

const panelSettingsState = {
	closeTimer: null,
	isBound: false,
	locked: false,
	updateUploadAbortController: null,
	currentMainPage: 'config',
	currentConfigPage: 'options',
	settingsLoading: false,
};

const settingsState = {
	webTitle: 'IpacPanel',
	listen: '127.0.0.1:25555',
	webEnableHttps: false,
	webForceHttps: false,
	webPrivateKeyPath: './data/cert/key',
	webPublicKeyPath: './data/cert/pem',
	historySize: 27,
	autoStartInterval: 200,
	autoRestartInterval: 1000,
	instanceUpdateStagingDir: '!InstanceUpdate',
	instanceUpdateAutoCreate: false,
	taskTimezone: '',
	trustedProxyIps: ['127.0.0.1'],
	metricsEnabled: true,
	metricsPublicDashboard: false,
	metricsMemoryMaxMin: 30,
	metricsStorageMode: 'memory',
	metricsSqliteMaxDay: 7,
	metricsSqliteCompactAfterDay: 2,
	metricsDiskDeviceFilter: [],
	metricsNetworkDeviceFilter: [],
	powEnabled: true,
	powSteps: 1250000,
	powTimestampMaxSkew: 60,
	debug: false,
};

const DEFAULT_WEB_TITLE = 'IpacPanel';
const DEFAULT_LISTEN = '127.0.0.1:25555';
const DEFAULT_WEB_PRIVATE_KEY_PATH = './data/cert/key';
const DEFAULT_WEB_PUBLIC_KEY_PATH = './data/cert/pem';
const DEFAULT_INSTANCE_UPDATE_STAGING_DIR = '!InstanceUpdate';
const DEFAULT_TASK_TIMEZONE = '';
const MIN_HISTORY_SIZE = 2;
const MAX_HISTORY_SIZE = 65536;
const MAX_INTERVAL_MS = 86400000;
const MAX_METRICS_MEMORY_MIN = 10080;
const MAX_METRICS_SQLITE_DAY = 36500;
const DEFAULT_POW_STEPS = 1250000;
const MIN_POW_STEPS = 100000;
const MAX_POW_STEPS = 5000000;
const DEFAULT_POW_TIMESTAMP_SKEW = 60;
const MIN_POW_TIMESTAMP_SKEW = 10;
const MAX_POW_TIMESTAMP_SKEW = 300;

const normalizeWebTitle = (value) => {
	const title = String(value || '').trim();
	return title || DEFAULT_WEB_TITLE;
};

const normalizeListen = (value) => {
	const listen = String(value || '').trim();
	return listen || DEFAULT_LISTEN;
};

const clampInteger = (value, fallback, minValue, maxValue) => {
	const number = Number(value);
	if (!Number.isFinite(number)) return fallback;
	return Math.min(maxValue, Math.max(minValue, Math.trunc(number)));
};

const normalizeStringList = (value) => InputValidation.normalizeTrustedProxyIps(value);

const normalizeTrustedProxyIpsInput = () => {
	const value = normalizeStringList(dom.trustedProxyIps.value || '').join('\n');
	dom.trustedProxyIps.value = value;
	return value;
};

const truncateInputValue = (input, maxLength) => {
	const value = InputValidation.truncateText(input.value || '', maxLength).trim();
	input.value = value;
	return value;
};

const normalizeMetricsStorageMode = (value) => {
	const mode = String(value || '').trim().toLowerCase();
	return mode === 'sqlite' ? 'sqlite' : 'memory';
};

const normalizeMetricsDeviceFilter = (value) => InputValidation.normalizeDeviceFilter(value);

const normalizeMetricsDeviceFilterInput = (input) => {
	const value = normalizeMetricsDeviceFilter(input?.value || '');
	if (input) {
		input.value = value.join('\n');
	}
	return value;
};

const setDocumentTitle = (title) => {
	return applyWebTitle(normalizeWebTitle(title));
};

const setSettingsStatus = (text, error = false) => {
	if (!dom.settingsStatus) return;
	dom.settingsStatus.textContent = String(text || '');
	dom.settingsStatus.classList.toggle('error', !!error);
};

const rejectSettingsField = (message, input) => {
	setSettingsStatus(message, true);
	input.focus();
	return false;
};

const settingsFieldInputs = {
	webTitle: () => dom.webTitle,
	listen: () => dom.listen,
	webPrivateKeyPath: () => dom.webPrivateKeyPath,
	webPublicKeyPath: () => dom.webPublicKeyPath,
	instanceUpdateStagingDir: () => dom.instanceUpdateStagingDir,
	taskTimezone: () => dom.taskTimezone,
	trustedProxyIps: () => dom.trustedProxyIps,
};

const getSettingsFieldInput = (field) => {
	const resolveInput = settingsFieldInputs[field];
	if (typeof resolveInput !== 'function') {
		throw new Error(`缺失设置字段输入映射: ${String(field || '')}`);
	}
	const input = resolveInput();
	if (!input) {
		throw new Error(`缺少设置字段输入元素: ${String(field || '')}`);
	}
	return input;
};

const settingsFieldConfigPages = {
	webTitle: 'options',
	listen: 'options',
	instanceUpdateStagingDir: 'options',
	taskTimezone: 'options',
	trustedProxyIps: 'options',
	webPrivateKeyPath: 'web',
	webPublicKeyPath: 'web',
};

const rejectSettingsValidation = (result) => {
	if (result?.ok !== false) {
		return false;
	}
	const page = settingsFieldConfigPages[result.field];
	if (page) applyConfigPage(page);
	const input = getSettingsFieldInput(result.field);
	if (page === 'web') {
		setWebStatus(result.message || 'WEB SETTINGS INVALID', true);
		input.focus();
		return false;
	}
	return rejectSettingsField(result.message || 'SETTINGS INVALID', input);
};

const readClampedInteger = (input, fallback, minValue, maxValue) => {
	const raw = String(input.value ?? '').trim();
	const value = Number.parseInt(raw, 10);
	if (raw === '' || !Number.isInteger(value)) {
		return fallback;
	}
	return Math.min(maxValue, Math.max(minValue, value));
};

const syncMetricsStorageModeFields = () => {
	const storageMode = normalizeMetricsStorageMode(dom.metricsStorageMode.value);
	dom.metricsMemoryGroup.classList.toggle('hidden', storageMode !== 'memory');
	dom.metricsSqliteGroup.classList.toggle('hidden', storageMode !== 'sqlite');
};

const setPowStatus = (text, error = false) => {
	if (!dom.powStatus) return;
	dom.powStatus.textContent = String(text || '');
	dom.powStatus.classList.toggle('error', !!error);
};

const setMetricsStatus = (text, error = false) => {
	if (!dom.metricsStatus) return;
	dom.metricsStatus.textContent = String(text || '');
	dom.metricsStatus.classList.toggle('error', !!error);
};

const setWebStatus = (text, error = false) => {
	if (!dom.webStatus) return;
	dom.webStatus.textContent = String(text || '');
	dom.webStatus.classList.toggle('error', !!error);
};

const setDebugStatus = (text, error = false) => {
	if (!dom.debugStatus) return;
	dom.debugStatus.textContent = String(text || '');
	dom.debugStatus.classList.toggle('error', !!error);
};

const setWebUiStatus = (text, error = false) => {
	if (!dom.webUiStatus) return;
	dom.webUiStatus.textContent = String(text || '');
	dom.webUiStatus.classList.toggle('error', !!error);
};

const renderWebUiSettings = () => {
	if (dom.webUiCtrlCConfirm) {
		dom.webUiCtrlCConfirm.checked = getWebUiCtrlCConfirm();
	}
	setWebUiStatus('');
};

const setSettingsSaveDisabled = (disabled) => {
	[dom.settingsSave, dom.metricsSave, dom.webSave, dom.powSave, dom.debugSave].forEach((button) => {
		if (button) button.disabled = !!disabled;
	});
};

const clearSettingsFormForLoad = () => {
	[
		dom.webTitle,
		dom.listen,
		dom.webPrivateKeyPath,
		dom.webPublicKeyPath,
		dom.historySize,
		dom.autoStartInterval,
		dom.autoRestartInterval,
		dom.instanceUpdateStagingDir,
		dom.taskTimezone,
		dom.trustedProxyIps,
		dom.metricsMemoryMaxMin,
		dom.metricsSqliteMaxDay,
		dom.metricsSqliteCompactAfterDay,
		dom.metricsDiskDeviceFilter,
		dom.metricsNetworkDeviceFilter,
		dom.powSteps,
		dom.powTimestampMaxSkew,
	].forEach((input) => {
		if (input) input.value = '';
	});
	if (dom.powEnabled) dom.powEnabled.checked = false;
	if (dom.webEnableHttps) dom.webEnableHttps.checked = false;
	if (dom.webForceHttps) dom.webForceHttps.checked = false;
	if (dom.metricsEnabled) dom.metricsEnabled.checked = false;
	if (dom.metricsPublicDashboard) dom.metricsPublicDashboard.checked = false;
	if (dom.metricsStorageMode) dom.metricsStorageMode.value = 'memory';
	if (dom.debugEnabled) dom.debugEnabled.checked = false;
	if (dom.instanceUpdateAutoCreate) dom.instanceUpdateAutoCreate.checked = false;
	setSettingsStatus('LOADING...');
	setMetricsStatus('LOADING...');
	setWebStatus('LOADING...');
	setPowStatus('LOADING...');
	setDebugStatus('LOADING...');
};

const beginSettingsLoad = () => {
	panelSettingsState.settingsLoading = true;
	if (dom.card) dom.card.classList.add('modal-card-loading');
	clearSettingsFormForLoad();
	setSettingsSaveDisabled(true);
};

const finishSettingsLoad = (loaded) => {
	panelSettingsState.settingsLoading = false;
	if (dom.card) dom.card.classList.remove('modal-card-loading');
	setSettingsSaveDisabled(!loaded);
};

const applyConfigPage = (page) => {
	const targetPage = page === 'metrics' || page === 'web' || page === 'pow' ? page : 'options';
	panelSettingsState.currentConfigPage = targetPage;
	dom.optionsConfigTab.classList.toggle('active', targetPage === 'options');
	dom.metricsConfigTab.classList.toggle('active', targetPage === 'metrics');
	dom.webConfigTab.classList.toggle('active', targetPage === 'web');
	dom.powConfigTab.classList.toggle('active', targetPage === 'pow');
	dom.optionsPage.classList.toggle('active', targetPage === 'options');
	dom.metricsPage.classList.toggle('active', targetPage === 'metrics');
	dom.webPage.classList.toggle('active', targetPage === 'web');
	dom.powPage.classList.toggle('active', targetPage === 'pow');
};

const applyMainPage = async (page, subPage = null) => {
	const targetPage = (!state.isAdmin)
		? 'user'
		: (page === 'upload' || page === 'debug' || page === 'web-ui' || page === 'user' ? page : 'config');
	panelSettingsState.currentMainPage = targetPage;
	dom.configMainTab.classList.toggle('active', targetPage === 'config');
	dom.webUiMainTab.classList.toggle('active', targetPage === 'web-ui');
	dom.userMainTab.classList.toggle('active', targetPage === 'user');
	dom.uploadMainTab.classList.toggle('active', targetPage === 'upload');
	dom.debugMainTab.classList.toggle('active', targetPage === 'debug');
	dom.configTabs.classList.toggle('hidden', targetPage !== 'config');
	dom.userTabs.classList.toggle('hidden', targetPage !== 'user');
	if (targetPage === 'config') {
		userTab?.deactivatePages?.();
		applyConfigPage(subPage || panelSettingsState.currentConfigPage);
	} else if (targetPage === 'user') {
		dom.optionsPage.classList.remove('active');
		dom.metricsPage.classList.remove('active');
		dom.webPage.classList.remove('active');
		dom.powPage.classList.remove('active');
		const userTargetSubPage = (!state.isAdmin) ? 'me' : (subPage || userTab?.getCurrentPage?.() || 'me');
		await userTab?.applyUserPage?.(userTargetSubPage);
	} else {
		userTab?.deactivatePages?.();
		dom.optionsPage.classList.remove('active');
		dom.metricsPage.classList.remove('active');
		dom.webPage.classList.remove('active');
		dom.powPage.classList.remove('active');
	}
	dom.webUiPage.classList.toggle('active', targetPage === 'web-ui');
	dom.uploadPage.classList.toggle('active', targetPage === 'upload');
	dom.debugPage.classList.toggle('active', targetPage === 'debug');
};

const buildRuntimeSettingsSnapshot = () => ({
	webTitle: settingsState.webTitle,
	listen: settingsState.listen,
	web: {
		enableHttps: settingsState.webEnableHttps,
		forceHttps: settingsState.webForceHttps,
		privateKeyPath: settingsState.webPrivateKeyPath,
		publicKeyPath: settingsState.webPublicKeyPath,
	},
	historySize: settingsState.historySize,
	autoStartInterval: settingsState.autoStartInterval,
	autoRestartInterval: settingsState.autoRestartInterval,
	instanceUpdateStagingDir: settingsState.instanceUpdateStagingDir,
	taskTimezone: settingsState.taskTimezone,
	trustedProxyIps: [...settingsState.trustedProxyIps],
	metrics: {
		enabled: settingsState.metricsEnabled,
		publicDashboard: settingsState.metricsPublicDashboard,
		memoryMaxMin: settingsState.metricsMemoryMaxMin,
		storageMode: settingsState.metricsStorageMode,
		sqliteMaxDay: settingsState.metricsSqliteMaxDay,
		sqliteCompactAfterDay: settingsState.metricsSqliteCompactAfterDay,
		diskDeviceFilter: [...settingsState.metricsDiskDeviceFilter],
		networkDeviceFilter: [...settingsState.metricsNetworkDeviceFilter],
	},
	pow: {
		enabled: settingsState.powEnabled,
		steps: settingsState.powSteps,
		timestampMaxSkew: settingsState.powTimestampMaxSkew,
	},
	debug: settingsState.debug,
});

const dispatchRuntimeSettingsApplied = (previousSettings) => {
	window.dispatchEvent(new CustomEvent('ipacpanel:settings-applied', {
		detail: {
			previous: previousSettings,
			current: buildRuntimeSettingsSnapshot(),
		},
	}));
};

const renderSettings = (data = {}, options = {}) => {
	const applyRuntime = options.applyRuntime !== false;
	const previousSettings = buildRuntimeSettingsSnapshot();
	settingsState.webTitle = normalizeWebTitle(data.web_title);
	settingsState.listen = normalizeListen(data.listen);
	settingsState.webEnableHttps = !!data.web?.enable_https;
	settingsState.webForceHttps = !!data.web?.force_https;
	settingsState.webPrivateKeyPath = String(data.web?.private_key_path || DEFAULT_WEB_PRIVATE_KEY_PATH).trim();
	settingsState.webPublicKeyPath = String(data.web?.public_key_path || DEFAULT_WEB_PUBLIC_KEY_PATH).trim();
	settingsState.historySize = clampInteger(data.history_size, 27, MIN_HISTORY_SIZE, MAX_HISTORY_SIZE);
	settingsState.autoStartInterval = clampInteger(data.auto_start_interval, 200, 0, MAX_INTERVAL_MS);
	settingsState.autoRestartInterval = clampInteger(data.auto_restart_interval, 1000, 0, MAX_INTERVAL_MS);
	settingsState.instanceUpdateStagingDir = String(data.instance_update_staging_dir || DEFAULT_INSTANCE_UPDATE_STAGING_DIR).trim();
	settingsState.instanceUpdateAutoCreate = !!data.instance_update_auto_create;
	settingsState.taskTimezone = String(data.task_timezone || DEFAULT_TASK_TIMEZONE).trim();
	settingsState.trustedProxyIps = normalizeStringList(data.trusted_proxy_ips);
	const metrics = data.metrics || {};
	settingsState.metricsEnabled = !!metrics.enabled;
	settingsState.metricsPublicDashboard = !!metrics.public_dashboard;
	settingsState.metricsMemoryMaxMin = clampInteger(metrics.memory_max_min, 30, 1, MAX_METRICS_MEMORY_MIN);
	settingsState.metricsStorageMode = normalizeMetricsStorageMode(metrics.storage_mode);
	settingsState.metricsSqliteMaxDay = clampInteger(metrics.sqlite_max_day, 7, 0, MAX_METRICS_SQLITE_DAY);
	settingsState.metricsSqliteCompactAfterDay = clampInteger(metrics.sqlite_compact_after_day, 2, 0, MAX_METRICS_SQLITE_DAY);
	settingsState.metricsDiskDeviceFilter = normalizeMetricsDeviceFilter(metrics.disk_device_filter);
	settingsState.metricsNetworkDeviceFilter = normalizeMetricsDeviceFilter(metrics.network_device_filter);
	const pow = data.pow || {};
	settingsState.powEnabled = !!pow.enabled;
	settingsState.powSteps = clampInteger(pow.steps, DEFAULT_POW_STEPS, MIN_POW_STEPS, MAX_POW_STEPS);
	settingsState.powTimestampMaxSkew = clampInteger(pow.timestamp_max_skew, DEFAULT_POW_TIMESTAMP_SKEW, MIN_POW_TIMESTAMP_SKEW, MAX_POW_TIMESTAMP_SKEW);
	settingsState.debug = !!data.debug;
	if (dom.webTitle) {
		dom.webTitle.value = settingsState.webTitle;
	}
	if (dom.listen) dom.listen.value = settingsState.listen;
	if (dom.webEnableHttps) dom.webEnableHttps.checked = settingsState.webEnableHttps;
	if (dom.webForceHttps) dom.webForceHttps.checked = settingsState.webForceHttps;
	if (dom.webPrivateKeyPath) dom.webPrivateKeyPath.value = settingsState.webPrivateKeyPath;
	if (dom.webPublicKeyPath) dom.webPublicKeyPath.value = settingsState.webPublicKeyPath;
	if (dom.historySize) dom.historySize.value = String(settingsState.historySize);
	if (dom.autoStartInterval) dom.autoStartInterval.value = String(settingsState.autoStartInterval);
	if (dom.autoRestartInterval) dom.autoRestartInterval.value = String(settingsState.autoRestartInterval);
	if (dom.instanceUpdateStagingDir) dom.instanceUpdateStagingDir.value = settingsState.instanceUpdateStagingDir;
	if (dom.instanceUpdateAutoCreate) dom.instanceUpdateAutoCreate.checked = settingsState.instanceUpdateAutoCreate;
	if (dom.taskTimezone) dom.taskTimezone.value = settingsState.taskTimezone;
	if (dom.trustedProxyIps) dom.trustedProxyIps.value = settingsState.trustedProxyIps.join('\n');
	if (dom.metricsEnabled) dom.metricsEnabled.checked = settingsState.metricsEnabled;
	if (dom.metricsPublicDashboard) dom.metricsPublicDashboard.checked = settingsState.metricsPublicDashboard;
	if (dom.metricsMemoryMaxMin) dom.metricsMemoryMaxMin.value = String(settingsState.metricsMemoryMaxMin);
	if (dom.metricsStorageMode) dom.metricsStorageMode.value = settingsState.metricsStorageMode;
	if (dom.metricsSqliteMaxDay) dom.metricsSqliteMaxDay.value = String(settingsState.metricsSqliteMaxDay);
	if (dom.metricsSqliteCompactAfterDay) dom.metricsSqliteCompactAfterDay.value = String(settingsState.metricsSqliteCompactAfterDay);
	if (dom.metricsDiskDeviceFilter) dom.metricsDiskDeviceFilter.value = settingsState.metricsDiskDeviceFilter.join('\n');
	if (dom.metricsNetworkDeviceFilter) dom.metricsNetworkDeviceFilter.value = settingsState.metricsNetworkDeviceFilter.join('\n');
	syncMetricsStorageModeFields();
	if (dom.powEnabled) dom.powEnabled.checked = settingsState.powEnabled;
	if (dom.powSteps) dom.powSteps.value = String(settingsState.powSteps);
	if (dom.powTimestampMaxSkew) dom.powTimestampMaxSkew.value = String(settingsState.powTimestampMaxSkew);
	if (dom.debugEnabled) {
		dom.debugEnabled.checked = settingsState.debug;
	}
	setDocumentTitle(settingsState.webTitle);
	setSettingsStatus('');
	setMetricsStatus('');
	setWebStatus('');
	setPowStatus('');
	setDebugStatus('');
	if (applyRuntime) {
		dispatchRuntimeSettingsApplied(previousSettings);
	}
};

const refreshSettings = async () => {
	const result = await fetchSettings();
	if (!result.ok) {
		setSettingsStatus(result.error || 'LOAD SETTINGS FAILED', true);
		setMetricsStatus('LOAD SETTINGS FAILED', true);
		setWebStatus('LOAD SETTINGS FAILED', true);
		setPowStatus('LOAD SETTINGS FAILED', true);
		setDebugStatus('LOAD SETTINGS FAILED', true);
		return false;
	}
	renderSettings(result.data || {}, { applyRuntime: false });
	return true;
};

const buildConfigSettingsPayload = () => {
	const webTitle = normalizeWebTitle(truncateInputValue(dom.webTitle, InputValidation.settings.limits.webTitle));
	const listen = normalizeListen(truncateInputValue(dom.listen, InputValidation.settings.limits.listen));
	const instanceUpdateStagingDir = truncateInputValue(dom.instanceUpdateStagingDir, InputValidation.settings.limits.instanceUpdateStagingDir);
	const taskTimezone = truncateInputValue(dom.taskTimezone, InputValidation.settings.limits.taskTimezone);
	const trustedProxyIpsText = normalizeTrustedProxyIpsInput();
	const validationResult = InputValidation.settings.validateGeneralTextFields({ webTitle, listen, instanceUpdateStagingDir, taskTimezone, trustedProxyIpsText });
	if (!validationResult.ok) {
		return { ok: false, validationResult };
	}
	const webPrivateKeyPath = truncateInputValue(dom.webPrivateKeyPath, InputValidation.settings.limits.webPrivateKeyPath);
	const webPublicKeyPath = truncateInputValue(dom.webPublicKeyPath, InputValidation.settings.limits.webPublicKeyPath);
	const webValidationResult = InputValidation.settings.validateWebTextFields({ webPrivateKeyPath, webPublicKeyPath });
	if (!webValidationResult.ok) {
		return { ok: false, validationResult: webValidationResult };
	}
	const historySize = readClampedInteger(dom.historySize, 27, MIN_HISTORY_SIZE, MAX_HISTORY_SIZE);
	const autoStartInterval = readClampedInteger(dom.autoStartInterval, 200, 0, MAX_INTERVAL_MS);
	const autoRestartInterval = readClampedInteger(dom.autoRestartInterval, 1000, 0, MAX_INTERVAL_MS);
	const trustedProxyIps = normalizeStringList(trustedProxyIpsText);
	const storageMode = normalizeMetricsStorageMode(dom.metricsStorageMode.value);
	const memoryMaxMin = readClampedInteger(dom.metricsMemoryMaxMin, 30, 1, MAX_METRICS_MEMORY_MIN);
	const sqliteMaxDay = readClampedInteger(dom.metricsSqliteMaxDay, 7, 0, MAX_METRICS_SQLITE_DAY);
	const sqliteCompactAfterDay = readClampedInteger(dom.metricsSqliteCompactAfterDay, 2, 0, MAX_METRICS_SQLITE_DAY);
	const diskDeviceFilter = normalizeMetricsDeviceFilterInput(dom.metricsDiskDeviceFilter);
	const networkDeviceFilter = normalizeMetricsDeviceFilterInput(dom.metricsNetworkDeviceFilter);
	const steps = readClampedInteger(dom.powSteps, DEFAULT_POW_STEPS, MIN_POW_STEPS, MAX_POW_STEPS);
	const timestampMaxSkew = readClampedInteger(dom.powTimestampMaxSkew, DEFAULT_POW_TIMESTAMP_SKEW, MIN_POW_TIMESTAMP_SKEW, MAX_POW_TIMESTAMP_SKEW);
	return {
		ok: true,
		payload: {
			web_title: webTitle,
			listen,
			history_size: historySize,
			auto_start_interval: autoStartInterval,
			auto_restart_interval: autoRestartInterval,
			instance_update_staging_dir: instanceUpdateStagingDir,
			instance_update_auto_create: dom.instanceUpdateAutoCreate ? dom.instanceUpdateAutoCreate.checked : false,
			task_timezone: taskTimezone,
			trusted_proxy_ips: trustedProxyIps,
			web: {
				enable_https: dom.webEnableHttps.checked,
				force_https: dom.webForceHttps.checked,
				private_key_path: webPrivateKeyPath,
				public_key_path: webPublicKeyPath,
			},
			metrics: {
				enabled: dom.metricsEnabled.checked,
				public_dashboard: !!dom.metricsPublicDashboard.checked,
				storage_mode: storageMode,
				memory_max_min: memoryMaxMin,
				sqlite_max_day: sqliteMaxDay,
				sqlite_compact_after_day: sqliteCompactAfterDay,
				disk_device_filter: diskDeviceFilter,
				network_device_filter: networkDeviceFilter,
			},
			pow: {
				enabled: dom.powEnabled.checked,
				steps,
				timestamp_max_skew: timestampMaxSkew,
			},
		},
	};
};

const saveConfigSettings = async (setStatus, fallbackError) => {
	if (panelSettingsState.settingsLoading) return false;
	const payloadResult = buildConfigSettingsPayload();
	if (!payloadResult.ok) {
		rejectSettingsValidation(payloadResult.validationResult);
		return false;
	}
	setStatus('');
	const result = await updateSettings(payloadResult.payload);
	if (!result.ok) {
		setStatus(result.error || fallbackError, true);
		return false;
	}
	renderSettings(result.data || payloadResult.payload);
	setStatus('SAVED');
	closeModal();
	return true;
};

const saveSettings = async () => {
	return await saveConfigSettings(setSettingsStatus, 'SAVE SETTINGS FAILED');
};

const saveWebSettings = async () => {
	return await saveConfigSettings(setWebStatus, 'SAVE WEB FAILED');
};

const saveMetricsSettings = async () => {
	return await saveConfigSettings(setMetricsStatus, 'SAVE METRICS FAILED');
};

const savePowSettings = async () => {
	return await saveConfigSettings(setPowStatus, 'SAVE POW FAILED');
};

const saveDebugSettings = async () => {
	if (panelSettingsState.settingsLoading) return false;
	const debug = dom.debugEnabled.checked;
	setDebugStatus('');
	const result = await updateSettings({ debug });
	if (!result.ok) {
		setDebugStatus(result.error || 'SAVE DEBUG FAILED', true);
		return false;
	}
	renderSettings(result.data || { web_title: settingsState.webTitle, debug });
	setDebugStatus('SAVED');
	closeModal();
	return true;
};

const saveWebUiSettings = () => {
	const saved = setWebUiCtrlCConfirm(!!dom.webUiCtrlCConfirm?.checked);
	if (!saved) {
		setWebUiStatus('SAVE WEB UI FAILED', true);
		return false;
	}
	setWebUiStatus('SAVED');
	closeModal();
	return true;
};

const restartControllerFromSettings = async () => {
	const ok = await showConfirm('确认后管理进程将会重启. 实例进程会继续运行, 页面可能短暂断开.', { title: 'RESTART CONTROLLER', okText: 'RESTART' });
	if (!ok) return false;
	setDebugStatus('RESTARTING');
	const result = await restartController();
	if (!result.ok) {
		setDebugStatus(result.error || 'RESTART FAILED', true);
		return false;
	}
	void showAlert('管理进程正在重启, 请稍候后刷新页面或等待页面自动恢复.', { title: 'RESTARTING', okText: 'OK' });
	return true;
};

const stopDaemonFromSettings = async () => {
	const ok = await showConfirm('确认后守护进程将直接退出. 所有运行中的实例将被终止.', { title: 'STOP DAEMON', okText: 'STOP' });
	if (!ok) return false;
	setDebugStatus('STOPPING');
	const result = await stopDaemon();
	if (!result.ok) {
		setDebugStatus(result.error || 'STOP DAEMON FAILED', true);
		return false;
	}
	setDebugStatus('STOPPED');
	void showAlert('守护进程已停止, 所有实例与管理进程已退出.', { title: 'STOPPED', okText: 'OK' });
	return true;
};

const setActionStatus = (text, error = false) => {
	if (!dom.actionStatus) return;
	dom.actionStatus.textContent = String(text || '');
	dom.actionStatus.classList.toggle('error', !!error);
};

const renderControllerUpdateActions = () => {
	if (dom.apply) {
		dom.apply.disabled = panelSettingsState.locked || !panelSettingsState.selectedFile;
		dom.apply.textContent = panelSettingsState.selectedFile ? 'UPLOAD' : 'UPDATE';
	}
	if (dom.cancel) dom.cancel.disabled = panelSettingsState.locked;
};

const setLocked = (locked) => {
	panelSettingsState.locked = !!locked;
	dom.dropzone.classList.toggle('locked', panelSettingsState.locked);
	renderControllerUpdateActions();
};

const setUploadError = (text = '') => {
	if (!dom.error) return;
	const message = String(text || '').trim();
	dom.error.textContent = message;
	dom.error.classList.toggle('hidden', !message);
};

const validateControllerUpdateFile = (file) => {
	if (!file) {
		return '请选择更新压缩包.';
	}
	const name = String(file.name || '').trim();
	if (!name.toLowerCase().endsWith('.zip')) {
		return '管理进程更新只支持 .zip 压缩包.';
	}
	return '';
};

const renderEmptyControllerUpdate = () => {
	dom.progressWrap.classList.add('hidden');
	if (dom.fileName) dom.fileName.textContent = '';
	if (dom.loaded) dom.loaded.textContent = '0 B / 0 B';
	if (dom.percent) dom.percent.textContent = '0%';
	if (dom.status) dom.status.textContent = 'WAITING';
	if (dom.progress) dom.progress.style.width = '0%';
	setUploadError('');
	setActionStatus('');
};

const renderStatus = (options = {}) => {
	if (options.clearSelectedFile === true) {
		panelSettingsState.selectedFile = null;
	}
	if (!panelSettingsState.selectedFile) {
		renderEmptyControllerUpdate();
	}
	renderControllerUpdateActions();
};

const stageControllerUpdateFile = (file) => {
	const validationError = validateControllerUpdateFile(file);
	if (validationError) {
		panelSettingsState.selectedFile = null;
		renderEmptyControllerUpdate();
		setUploadError(validationError);
		setActionStatus('SELECT FAILED', true);
		renderControllerUpdateActions();
		return false;
	}
	panelSettingsState.selectedFile = file;
	updateProgress(file, 0, 'WAITING');
	setActionStatus('READY TO UPLOAD');
	renderControllerUpdateActions();
	return true;
};

const closeModal = () => {
	if (panelSettingsState.locked) return;
	panelSettingsState.closeTimer = closeAnimatedModal(dom.modal, panelSettingsState.closeTimer, null, 240);
};

const updateProgress = (file, loaded, status = 'UPLOADING') => {
	const total = Math.max(0, file.size || 0);
	const safeLoaded = Math.max(0, Math.min(total, loaded || 0));
	const percent = total > 0 ? Math.min(100, Math.round((safeLoaded / total) * 100)) : 100;
	dom.progressWrap.classList.remove('hidden');
	if (dom.fileName) dom.fileName.textContent = file.name || '';
	if (dom.loaded) dom.loaded.textContent = `${formatFileSize(safeLoaded)} / ${formatFileSize(total)}`;
	if (dom.percent) dom.percent.textContent = `${percent}%`;
	if (dom.status) dom.status.textContent = status;
	if (dom.progress) dom.progress.style.width = `${percent}%`;
	setUploadError('');
};


const uploadControllerUpdateChunkWithRetry = async (uploadId, index, chunk, onProgress, options = {}) => {
	let lastError = null;
	for (let attempt = 1; attempt <= UPDATE_UPLOAD_RETRY_COUNT; attempt += 1) {
		try {
			await uploadControllerUpdateChunk(uploadId, index, chunk, onProgress, options);
			return;
		} catch (error) {
			lastError = error;
			if (error && error.name === 'AbortError') {
				throw error;
			}
			if (attempt >= UPDATE_UPLOAD_RETRY_COUNT) {
				break;
			}
			await delay(UPDATE_UPLOAD_RETRY_DELAY_MS);
		}
	}
	throw lastError || new Error(`分块 ${index} 上传失败`);
};

const uploadControllerUpdateChunks = async (file, uploadId, chunkSize, chunkCount, signal) => {
	const chunkProgress = new Array(chunkCount).fill(0);
	let uploaded = 0;
	let nextIndex = 0;
	const worker = async () => {
		while (nextIndex < chunkCount) {
			if (signal && signal.aborted) {
				const err = new Error('aborted');
				err.name = 'AbortError';
				throw err;
			}
			const index = nextIndex;
			nextIndex += 1;
			const start = index * chunkSize;
			const end = Math.min(file.size, start + chunkSize);
			const chunk = file.slice(start, end);
			await uploadControllerUpdateChunkWithRetry(uploadId, index, chunk, (loaded) => {
				const safeLoaded = Math.max(0, Math.min(chunk.size, loaded || 0));
				const previousLoaded = chunkProgress[index] || 0;
				const delta = safeLoaded - previousLoaded;
				chunkProgress[index] = safeLoaded;
				uploaded = Math.max(0, uploaded + delta);
				updateProgress(file, uploaded);
			}, { signal });
			const previousLoaded = chunkProgress[index] || 0;
			if (previousLoaded !== chunk.size) {
				chunkProgress[index] = chunk.size;
				uploaded = Math.max(0, uploaded + (chunk.size - previousLoaded));
			}
			updateProgress(file, uploaded);
		}
	};
	const workers = Array.from({ length: Math.min(UPDATE_UPLOAD_CONCURRENCY, chunkCount) }, () => worker());
	await Promise.all(workers);
};

const uploadFile = async (file, replaceMode = false) => {
	const validationError = validateControllerUpdateFile(file);
	if (validationError) {
		setUploadError(validationError);
		setActionStatus('UPLOAD FAILED', true);
		return false;
	}
	const chunkSize = file.size > UPDATE_UPLOAD_CHUNK_SIZE ? UPDATE_UPLOAD_CHUNK_SIZE : Math.max(file.size, 1);
	const chunkCount = Math.max(1, Math.ceil(file.size / chunkSize));
	setLocked(true);
	if (dom.replaceMode) dom.replaceMode.disabled = true;
	setUploadError('');
	setActionStatus('');
	updateProgress(file, 0, 'UPLOADING');
	const abortController = new AbortController();
	panelSettingsState.updateUploadAbortController = abortController;
	let uploadId = '';
	let shouldAbortRemote = true;
	try {
		const init = await initControllerUpdateUpload({
			name: String(file.name || '').trim(),
			size: file.size,
			chunk_size: chunkSize,
			chunk_count: chunkCount,
			replaceMode,
		});
		uploadId = init ? init.upload_id : '';
		if (!uploadId) throw new Error('UPLOAD INIT FAILED');
		await uploadControllerUpdateChunks(file, uploadId, chunkSize, chunkCount, abortController.signal);
		if (abortController.signal.aborted) {
			const err = new Error('aborted');
			err.name = 'AbortError';
			throw err;
		}
		updateProgress(file, file.size, 'VERIFYING');
		const completed = await completeControllerUpdateUpload(uploadId);
		shouldAbortRemote = false;
		if (completed && completed.replaced === true) {
			renderStatus({ clearSelectedFile: true });
			return { replaced: true };
		}
		renderStatus({ clearSelectedFile: true });
		setActionStatus('VERIFY PASSED');
		return { replaced: false };
	} catch (error) {
		abortController.abort();
		console.error('[面板更新] 上传失败:', error);
		setUploadError(getUploadErrorText(error));
		setActionStatus('UPLOAD FAILED', true);
		return false;
	} finally {
		if (shouldAbortRemote && uploadId) {
			await abortControllerUpdateUpload(uploadId).catch(() => null);
		}
		if (panelSettingsState.updateUploadAbortController === abortController) {
			panelSettingsState.updateUploadAbortController = null;
		}
		setLocked(false);
		if (dom.replaceMode) dom.replaceMode.disabled = false;
	}
};

const uploadSelectedFileAndApply = async () => {
	const file = panelSettingsState.selectedFile;
	if (!file) return false;
	const replaceMode = !!(dom.replaceMode && dom.replaceMode.checked);
	const ok = await showConfirm(replaceMode ? '替换模式将跳过版本校验并直接替换本机程序文件, 不会重启管理进程.' : '确认后将上传更新, 管理进程自动重启, 实例进程保持运行.', { title: 'UPDATE', okText: 'UPDATE' });
	if (!ok) return false;
	const uploaded = await uploadFile(file, replaceMode);
	if (!uploaded) return false;
	panelSettingsState.selectedFile = null;
	renderStatus({ clearSelectedFile: true });
	setLocked(false);
	if (uploaded.replaced) {
		setActionStatus('REPLACED');
		void showAlert('程序文件已替换, 重启服务后生效.', { title: 'REPLACED', okText: 'OK' });
		return true;
	}
	setActionStatus('RESTARTING');
	void showAlert('管理进程已更新并重启, 请稍候后刷新页面或等待页面自动恢复.', { title: 'RESTARTING', okText: 'OK' });
	return true;
};

const bindEvents = () => {
	if (panelSettingsState.isBound) return;
	panelSettingsState.isBound = true;
	userTab = bootUserManageTab({ closeModal });
	dom.close.addEventListener('click', closeModal);
	dom.configMainTab.addEventListener('click', () => applyMainPage('config'));
	dom.webUiMainTab.addEventListener('click', () => applyMainPage('web-ui'));
	dom.userMainTab.addEventListener('click', () => applyMainPage('user'));
	dom.uploadMainTab.addEventListener('click', () => applyMainPage('upload'));
	dom.debugMainTab.addEventListener('click', () => applyMainPage('debug'));
	dom.optionsConfigTab.addEventListener('click', () => applyConfigPage('options'));
	dom.metricsConfigTab.addEventListener('click', () => applyConfigPage('metrics'));
	dom.webConfigTab.addEventListener('click', () => applyConfigPage('web'));
	dom.powConfigTab.addEventListener('click', () => applyConfigPage('pow'));
	dom.settingsCancel.addEventListener('click', closeModal);
	dom.metricsCancel.addEventListener('click', closeModal);
	dom.webCancel.addEventListener('click', closeModal);
	dom.powCancel.addEventListener('click', closeModal);
	dom.debugCancel.addEventListener('click', closeModal);
	dom.webUiPage.addEventListener('submit', (event) => {
		event.preventDefault();
		saveWebUiSettings();
	});
	dom.webUiCancel.addEventListener('click', closeModal);
	dom.optionsPage.addEventListener('submit', (event) => {
		event.preventDefault();
		void withActionsDisabled(dom.optionsPage.querySelector('.modal-actions'), saveSettings);
	});
	dom.powPage.addEventListener('submit', (event) => {
		event.preventDefault();
		void withActionsDisabled(dom.powPage.querySelector('.modal-actions'), savePowSettings);
	});
	dom.metricsPage.addEventListener('submit', (event) => {
		event.preventDefault();
		void withActionsDisabled(dom.metricsPage.querySelector('.modal-actions'), saveMetricsSettings);
	});
	dom.webPage.addEventListener('submit', (event) => {
		event.preventDefault();
		void withActionsDisabled(dom.webPage.querySelector('.modal-actions'), saveWebSettings);
	});
	dom.metricsStorageMode.addEventListener('change', syncMetricsStorageModeFields);
	dom.trustedProxyIps.addEventListener('blur', normalizeTrustedProxyIpsInput);
	dom.debugSave.addEventListener('click', () => {
		void withActionsDisabled(dom.debugPage.querySelector('.modal-actions'), saveDebugSettings);
	});
	dom.restartController.addEventListener('click', () => {
		void withActionsDisabled(dom.restartController.parentElement, restartControllerFromSettings);
	});
	dom.stopDaemon.addEventListener('click', () => {
		void withActionsDisabled(dom.stopDaemon.parentElement, stopDaemonFromSettings);
	});
	dom.dropzone.addEventListener('click', () => {
		if (!panelSettingsState.locked) dom.fileInput.click();
	});
	dom.fileInput.addEventListener('change', () => {
		const file = dom.fileInput.files?.[0] || null;
		dom.fileInput.value = '';
		stageControllerUpdateFile(file);
	});
	dom.dropzone.addEventListener('dragover', (event) => {
		event.preventDefault();
		if (panelSettingsState.locked) return;
		dom.dropzone.classList.add('dragover');
	});
	dom.dropzone.addEventListener('dragleave', () => dom.dropzone.classList.remove('dragover'));
	dom.dropzone.addEventListener('drop', (event) => {
		event.preventDefault();
		dom.dropzone.classList.remove('dragover');
		if (panelSettingsState.locked) return;
		const dataTransfer = event.dataTransfer;
		stageControllerUpdateFile(dataTransfer && dataTransfer.files ? dataTransfer.files[0] || null : null);
	});
	dom.cancel.addEventListener('click', closeModal);
	dom.apply.addEventListener('click', () => {
		if (panelSettingsState.selectedFile) void uploadSelectedFileAndApply();
	});
};

export const bootPanelSettingsModal = () => {
	bindEvents();
	return {
		open: async () => {
			panelSettingsState.closeTimer = clearTimer(panelSettingsState.closeTimer);
			const isAdmin = !!state.isAdmin;
			dom.configMainTab.classList.toggle('hidden', !isAdmin);
			dom.webUiMainTab.classList.toggle('hidden', !isAdmin);
			dom.uploadMainTab.classList.toggle('hidden', !isAdmin);
			dom.debugMainTab.classList.toggle('hidden', !isAdmin);
			dom.userMainTab.classList.remove('hidden');

			userTab?.syncUserTabVisibility?.(isAdmin);

			openAnimatedModal(dom.modal);
			renderStatus({ clearSelectedFile: true });
			renderWebUiSettings();

			if (!isAdmin) {
				await applyMainPage('user', 'me');
				userTab?.focusMeNameAfterLoad?.();
				return;
			}

			applyMainPage('config', 'options');
			beginSettingsLoad();
			const loaded = await refreshSettings();
			finishSettingsLoad(loaded);
			if (loaded) dom.webTitle.focus();
		},
	};
};
