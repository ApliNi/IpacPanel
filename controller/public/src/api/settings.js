import { authedFetch, parseJsonData, postJsonData, withApiResult } from './core.js';

export const fetchPublicSettings = async () => {
	return await withApiResult(async () => {
		const res = await authedFetch('/api/settings/public', { suppressUnauthorizedEvent: true });
		return await parseJsonData(res);
	}, { logMessage: '[API] 获取公开设置失败:' });
};

export const fetchSettings = async () => {
	return await withApiResult(async () => {
		const res = await authedFetch('/api/settings/get');
		return await parseJsonData(res);
	}, { logMessage: '[API] 获取设置失败:' });
};

export const updateSettings = async (payload = {}) => {
	return await withApiResult(async () => {
		return await postJsonData('/api/settings/update', payload);
	}, { logMessage: '[API] 更新设置失败:' });
};

export const restartController = async () => {
	return await withApiResult(async () => {
		return await postJsonData('/api/settings/restart-controller', {});
	}, { logMessage: '[API] 重启管理进程失败:' });
};

export const stopDaemon = async () => {
	return await withApiResult(async () => {
		return await postJsonData('/api/settings/stop-daemon', {});
	}, { logMessage: '[API] 停止守护进程失败:' });
};
