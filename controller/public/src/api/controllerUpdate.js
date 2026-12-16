import { postJsonData, xhrUploadChunk } from './core.js';

export const initControllerUpdateUpload = async (payload) => {
	const { replaceMode, ...initPayload } = payload || {};
	if (replaceMode === undefined) {
		return await postJsonData('/api/controller/update/upload/init', payload);
	}
	return await postJsonData('/api/controller/update/upload/init', { ...initPayload, replace_mode: !!replaceMode });
};

export const completeControllerUpdateUpload = async (uploadId) => {
	return await postJsonData('/api/controller/update/upload/complete', { upload_id: uploadId });
};

export const abortControllerUpdateUpload = async (uploadId) => {
	return await postJsonData('/api/controller/update/upload/abort', { upload_id: uploadId });
};

export const uploadControllerUpdateChunk = (uploadId, index, chunk, onProgress, options = {}) => {
	return xhrUploadChunk('/api/controller/update/upload/chunk', chunk, {
		'X-Ipac-Upload-Id': String(uploadId || ''),
		'X-Ipac-Chunk-Index': String(index),
	}, onProgress, options);
};
