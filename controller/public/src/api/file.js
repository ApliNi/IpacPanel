import {
	authedFetch,
	createHttpError,
	parseJsonData,
	postJsonData,
	postEventStream,
	withApiResult,
	xhrUploadChunk,
} from './core.js';

const postFileAction = async (url, payload, { logMessage = '', signal } = {}) => {
	return await withApiResult(async () => {
		return await postJsonData(url, payload, { signal: signal || undefined });
	}, { logMessage });
};

export const triggerSilentDownload = (url) => {
	const downloadUrl = String(url || '').trim();
	if (!downloadUrl) {
		throw new Error('下载地址为空');
	}
	const iframe = document.createElement('iframe');
	iframe.src = downloadUrl;
	iframe.style.display = 'none';
	iframe.setAttribute('aria-hidden', 'true');
	document.body.appendChild(iframe);
	setTimeout(() => {
		iframe.remove();
	}, 5 * 60 * 1000);
};

const TEXT_UPLOAD_THRESHOLD_BYTES = 9 * 1024 * 1024;
const TEXT_UPLOAD_CHUNK_SIZE_BYTES = 9 * 1024 * 1024;
const TEXT_UPLOAD_CONCURRENCY = 4;
const TEXT_UPLOAD_RETRY_COUNT = 7;
const TEXT_UPLOAD_RETRY_DELAY_MS = 500;

const wait = (ms) => new Promise(resolve => setTimeout(resolve, ms));

const createTextBlob = (content) => new Blob([String(content == null ? '' : content)], { type: 'text/plain;charset=utf-8' });

// Byte length for the upload-size decision; prefer the caller's already-measured value to avoid a
// fresh full encode, and never build a Blob just to read `.size` on the small-file path.
const resolveTextByteLength = (content, byteLength) => {
	const known = Number(byteLength);
	if (Number.isFinite(known) && known >= 0) {
		return known;
	}
	return new TextEncoder().encode(String(content == null ? '' : content)).length;
};

const splitFilePath = (path) => {
	const normalized = String(path || '').replaceAll('\\', '/').replace(/^\/+/, '').replace(/\/+$/g, '');
	const slash = normalized.lastIndexOf('/');
	if (slash < 0) {
		return { dir: '', name: normalized };
	}
	return {
		dir: normalized.slice(0, slash),
		name: normalized.slice(slash + 1),
	};
};

const readEncodedFileHeader = (headers, headerName) => {
	const raw = headers.get(headerName);
	if (raw === null || raw === '') {
		throw new Error(`读取文件响应头缺少 ${headerName}`);
	}
	try {
		return decodeURIComponent(raw);
	} catch (error) {
		throw new Error(`读取文件响应头 ${headerName} 失败: ${error.message || String(error)}`);
	}
};

const readFileSizeHeader = (headers, buffer) => {
	const raw = headers.get('X-File-Size');
	if (raw === null || raw === '') {
		throw new Error('读取文件响应头缺少 X-File-Size');
	}
	const size = Number(raw);
	if (!Number.isSafeInteger(size) || size < 0) {
		throw new Error(`读取文件响应头 X-File-Size 失败: ${raw}`);
	}
	if (size !== buffer.byteLength) {
		throw new Error(`读取文件大小不一致: 响应头 ${size}, 实际 ${buffer.byteLength}`);
	}
	return size;
};

const isAbortError = (error) => error && error.name === 'AbortError';

const requireCompletedUploadResponse = (result) => {
	if (!result || typeof result !== 'object' || result.completed !== true) {
		throw new Error('上传协议异常: 缺少完成响应');
	}
	return result;
};

const uploadTextChunkWithRetry = async (instanceName, uploadId, index, chunk, options = {}) => {
	let lastError = null;
	for (let attempt = 1; attempt <= TEXT_UPLOAD_RETRY_COUNT; attempt += 1) {
		try {
			return await uploadFileChunk(instanceName, uploadId, index, chunk, null, { signal: options.signal || null });
		} catch (error) {
			lastError = error;
			if (isAbortError(error) || attempt >= TEXT_UPLOAD_RETRY_COUNT) {
				break;
			}
			await wait(TEXT_UPLOAD_RETRY_DELAY_MS);
		}
	}
	throw lastError || new Error(`分块 ${index} 上传失败`);
};

export const completeFileUploadWithRetry = async (name, uploadId, options = {}) => {
	const retryCount = Math.max(1, Number(options.retryCount) || TEXT_UPLOAD_RETRY_COUNT);
	const retryDelay = Math.max(0, Number(options.retryDelay) || TEXT_UPLOAD_RETRY_DELAY_MS);
	const signal = options.signal || null;
	let lastError = null;
	for (let attempt = 1; attempt <= retryCount; attempt += 1) {
		if (signal && signal.aborted) {
			const err = new Error('中止');
			err.name = 'AbortError';
			throw err;
		}
		try {
			return requireCompletedUploadResponse(await completeFileUpload(name, uploadId, { signal }));
		} catch (error) {
			lastError = error;
			if (isAbortError(error) || attempt >= retryCount) {
				break;
			}
			await wait(retryDelay * attempt);
		}
	}
	throw lastError || new Error('上传完成确认失败');
};

const uploadTextBlobAsFile = async (instanceName, dirPath, fileName, blob, overwrite, options = {}) => {
	return await withApiResult(async () => {
		const signal = options.signal || null;
		if (signal && signal.aborted) {
			const err = new Error('中止');
			err.name = 'AbortError';
			throw err;
		}
		const size = blob.size;
		const chunkSize = size > TEXT_UPLOAD_CHUNK_SIZE_BYTES ? TEXT_UPLOAD_CHUNK_SIZE_BYTES : Math.max(size, 1);
		const chunkCount = Math.max(1, Math.ceil(size / chunkSize));
		const initResult = await initFileUpload(instanceName, {
			path: dirPath,
			name: fileName,
			size,
			chunk_size: chunkSize,
			chunk_count: chunkCount,
			overwrite: !!overwrite,
		});
		const uploadId = initResult && typeof initResult === 'object' ? initResult.upload_id : '';
		if (!uploadId) {
			throw new Error('UPLOAD INIT FAILED');
		}

		let shouldAbort = true;
		try {
			let nextIndex = 0;
			const chunkResults = new Array(chunkCount).fill(null);
			const worker = async () => {
				while (nextIndex < chunkCount) {
					if (signal && signal.aborted) {
						const err = new Error('中止');
						err.name = 'AbortError';
						throw err;
					}
					const index = nextIndex;
					nextIndex += 1;
					const start = index * chunkSize;
					const end = Math.min(size, start + chunkSize);
					chunkResults[index] = await uploadTextChunkWithRetry(instanceName, uploadId, index, blob.slice(start, end), { signal });
				}
			};
			const workers = Array.from({ length: Math.min(TEXT_UPLOAD_CONCURRENCY, chunkCount) }, () => worker());
			await Promise.all(workers);
			if (signal && signal.aborted) {
				const err = new Error('中止');
				err.name = 'AbortError';
				throw err;
			}
			let result = chunkResults.find((item) => item && typeof item === 'object' && item.completed === true);
			if (!result) {
				result = await completeFileUploadWithRetry(instanceName, uploadId, { signal });
			}
			result = requireCompletedUploadResponse(result);
			shouldAbort = false;
			return result;
		} finally {
			if (shouldAbort) {
				await abortFileUpload(instanceName, uploadId).catch(() => null);
			}
		}
	}, { logMessage: `[API] 上传文本文件 ${fileName} 失败:` });
};

export const fetchFiles = async (name, path = '', fallback = false, page = 1, search = '', options = {}) => {
	return await withApiResult(async () => {
		return await postJsonData('/api/file/list', {
			instance: name,
			path,
			fallback: fallback === true,
			page: Math.max(1, Number(page) || 1),
			query: String(search || '').trim(),
			jump: !!(options && options.jump),
		}, { signal: options?.signal || undefined });
	}, {
		logMessage: `[API] 获取实例 ${name} 文件列表失败:`,
	});
};

export const downloadFileArchive = async (name, include, exclude = [], fallbackName = 'archive.zip') => {
	return await withApiResult(async () => {
		const data = await postJsonData('/api/file/archive', {
			instance: name,
			include: Array.isArray(include) ? include : [],
			exclude: Array.isArray(exclude) ? exclude : [],
		});
		const downloadUrl = String(data && data.download_url ? data.download_url : '').trim();
		const filename = String(data && data.filename ? data.filename : fallbackName).trim() || 'archive.zip';
		triggerSilentDownload(downloadUrl);
		return { download_url: downloadUrl, filename };
	}, {
		logMessage: '[API] 打包下载失败:',
	});
};

const createEmptyFile = async (name, path, fileName, content = '', overwrite = false) => {
	return await postFileAction('/api/file/create/file', {
		instance: name,
		path,
		name: fileName,
		content,
		overwrite: !!overwrite,
	}, { logMessage: '[API] 创建文件失败:' });
};

export const createDirectory = async (name, path, dirName) => {
	return await postFileAction('/api/file/create/dir', {
		instance: name,
		path,
		name: dirName,
	}, { logMessage: '[API] 创建目录失败:' });
};

export const renameFile = async (name, path, newName) => {
	return await postFileAction('/api/file/rename', {
		instance: name,
		path,
		new_name: newName,
	}, { logMessage: '[API] 重命名失败:' });
};

export const deleteFile = async (name, path) => {
	return await postFileAction('/api/file/delete', {
		instance: name,
		path,
	}, { logMessage: '[API] 删除失败:' });
};

export const readFileContent = async (name, path, options = {}) => {
	return await withApiResult(async () => {
		const res = await authedFetch('/api/file/read', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({
				instance: name,
				path,
				allow_large: !!(options && options.allowLarge),
			}),
		});
		if (!res.ok) {
			throw await createHttpError(res);
		}
		const buffer = await res.arrayBuffer().catch((error) => {
			throw new Error(`读取文件内容失败: ${error.message || String(error)}`);
		});
		const responsePath = readEncodedFileHeader(res.headers, 'X-File-Path');
		const responseName = readEncodedFileHeader(res.headers, 'X-File-Name');
		if (!responseName) {
			throw new Error('读取文件响应头缺少文件名');
		}
		return {
			path: responsePath,
			name: responseName,
			size: readFileSizeHeader(res.headers, buffer),
			content: new TextDecoder('utf-8', { fatal: false }).decode(buffer),
		};
	}, {
		logMessage: `[API] 读取文件 ${path} 失败:`,
	});
};

const saveFileContentDetailed = async (name, path, content) => {
	return await withApiResult(async () => {
		return await postJsonData('/api/file/save', { instance: name, path, content });
	}, { logMessage: `[API] 保存文件 ${path} 失败:` });
};

export const createTextFileAdaptive = async (name, path, fileName, content = '', overwrite = false, options = {}) => {
	const blob = createTextBlob(content);
	if (blob.size <= TEXT_UPLOAD_THRESHOLD_BYTES) {
		return await createEmptyFile(name, path, fileName, content, overwrite);
	}
	return await uploadTextBlobAsFile(name, path, fileName, blob, overwrite, options);
};

export const saveFileContentAdaptive = async (name, path, content, options = {}) => {
	if (resolveTextByteLength(content, options.byteLength) <= TEXT_UPLOAD_THRESHOLD_BYTES) {
		return await saveFileContentDetailed(name, path, content);
	}
	const target = splitFilePath(path);
	if (!target.name) {
		return await withApiResult(async () => {
			throw new Error('文件路径无效');
		}, { logMessage: `[API] 保存文件 ${path} 失败:` });
	}
	const blob = createTextBlob(content);
	return await uploadTextBlobAsFile(name, target.dir, target.name, blob, true, options);
};

export const initFileUpload = async (name, payload) => {
	return await postJsonData('/api/file/upload/init', Object.assign({}, payload || {}, { instance: name }));
};

export const abortFileUpload = async (name, uploadId) => {
	return await postJsonData('/api/file/upload/abort', { instance: name, upload_id: uploadId });
};

const completeFileUpload = async (name, uploadId, options = {}) => {
	return await postJsonData('/api/file/upload/complete', { instance: name, upload_id: uploadId }, { signal: options.signal || undefined });
};

export const uploadFileChunk = async (name, uploadId, index, chunk, onProgress, options = {}) => {
	return await xhrUploadChunk('/api/file/upload/chunk', chunk, {
		'X-Ipac-Upload-Id': uploadId || '',
		'X-Ipac-Chunk-Index': index,
		'X-Ipac-Instance': name || '',
	}, onProgress, options);
};

export const streamFileBatchAction = async (name, payload) => {
	return await postEventStream('/api/file/batch', Object.assign({}, payload || {}, { instance: name }));
};

export const streamFileExtractAction = async (name, payload, options = {}) => {
	return await postEventStream('/api/file/extract', Object.assign({}, payload || {}, { instance: name }), {
		signal: options && options.signal ? options.signal : undefined,
	});
};
