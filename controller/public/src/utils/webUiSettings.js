const WEB_UI_CTRL_C_CONFIRM_STORAGE_KEY = 'IpacPanel.webui.ctrlCConfirm';

export const getWebUiCtrlCConfirm = () => {
	try {
		const stored = localStorage.getItem(WEB_UI_CTRL_C_CONFIRM_STORAGE_KEY);
		if (stored === '0') return false;
		if (stored === '1') return true;
	} catch (error) {
		console.warn('[WEB UI] 读取 Ctrl+C 确认配置失败:', error);
	}
	return true;
};

export const setWebUiCtrlCConfirm = (enabled) => {
	try {
		localStorage.setItem(WEB_UI_CTRL_C_CONFIRM_STORAGE_KEY, enabled ? '1' : '0');
		return true;
	} catch (error) {
		console.warn('[WEB UI] 保存 Ctrl+C 确认配置失败:', error);
		return false;
	}
};
