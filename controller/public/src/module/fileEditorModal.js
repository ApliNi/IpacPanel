import { mainModalOverlay, state } from "../ui.js";
import { DEFAULT_UI_REFRESH_INTERVAL_MS, clearTimer, closeAnimatedModal, formatFileSize, openAnimatedModal, withActionsDisabled } from '../utils/utils.js';
import { readFileContent, saveFileContentAdaptive } from '../api/file.js';
import { showAlert, showConfirm } from './dialog.js';
const runtimeConfig = {
	monacoVsPath: '/lib/monaco-editor',
};

const monacoWorkerAssets = new Map([
	['editor', '/lib/monaco-editor/assets/editor.worker-_vAIFJDs.js'],
	['editorWorkerService', '/lib/monaco-editor/assets/editor.worker-_vAIFJDs.js'],
	['json', '/lib/monaco-editor/assets/json.worker-Csf_TLih.js'],
]);

const monacoNlsLanguages = new Set([
	'zh-cn',
	'zh-tw',
]);

const normalizeBrowserLanguage = (language) => String(language || '').trim().toLowerCase().replace(/_/g, '-');

let monacoLanguageDefaultsConfigured = false;

const resolveMonacoNlsLanguage = () => {
	const win = getGlobalWindow();
	const nav = win.navigator || {};
	const languages = Array.isArray(nav.languages) && nav.languages.length > 0 ? nav.languages : [nav.language, nav.userLanguage];
	for (const rawLanguage of languages) {
		const language = normalizeBrowserLanguage(rawLanguage);
		if (!language) {
			continue;
		}
		if (language === 'zh' || language === 'zh-hans' || language.startsWith('zh-cn') || language.startsWith('zh-sg')) {
			return 'zh-cn';
		}
		if (language === 'zh-hant' || language.startsWith('zh-tw') || language.startsWith('zh-hk') || language.startsWith('zh-mo')) {
			return 'zh-tw';
		}
		if (monacoNlsLanguages.has(language)) {
			return language;
		}
		const baseLanguage = language.split('-')[0];
		if (monacoNlsLanguages.has(baseLanguage)) {
			return baseLanguage;
		}
	}
	return '';
};

const getMonacoNlsModuleLanguage = (language) => String(language || '');

const getGlobalWindow = () => {
	if (typeof window === 'undefined') {
		throw new Error('浏览器运行时不可用');
	}
	return window;
};

const resolveRuntimeAssetUrl = (path) => {
	const win = getGlobalWindow();
	const baseUrl = win.document?.baseURI || win.location?.href || '';
	return new URL(path, baseUrl).href;
};

const configureMonacoEnvironment = () => {
	const win = getGlobalWindow();
	const existing = win.MonacoEnvironment && typeof win.MonacoEnvironment === 'object' ? win.MonacoEnvironment : {};
	win.MonacoEnvironment = {
		...existing,
		getWorker(_moduleId, label) {
			const workerLabel = String(label || 'editor').trim() || 'editor';
			const workerPath = monacoWorkerAssets.get(workerLabel) || monacoWorkerAssets.get('editor');
			const worker = new Worker(resolveRuntimeAssetUrl(workerPath), {
				type: 'module',
				name: workerLabel,
			});
			return worker;
		},
	};
};

const configureMonacoLanguageDefaults = (monaco) => {
	if (monacoLanguageDefaultsConfigured || !monaco?.languages) {
		return;
	}
	monacoLanguageDefaultsConfigured = true;

	const jsonDefaults = monaco.languages.json?.jsonDefaults;
	jsonDefaults?.setDiagnosticsOptions?.({
		validate: true,
		allowComments: true,
		trailingCommas: 'ignore',
		enableSchemaRequest: false,
		schemas: [],
	});
};

const getMonacoVsBaseUrl = () => String(runtimeConfig.monacoVsPath).replace(/\/+$/, '');

const getMonacoRuntime = () => {
	const win = getGlobalWindow();
	return win.monaco && win.monaco.editor ? win.monaco : null;
};

const getMonacoAmdLoader = () => {
	const win = getGlobalWindow();
	return typeof win.require === 'function' && typeof win.require.config === 'function' ? win.require : null;
};

const monacoAssetUrls = {
	css: './lib/monaco-editor/editor/editor.main.css',
	loader: './lib/monaco-editor/loader.js',
};

const loadMonacoStyleSheet = (url) => {
	const win = getGlobalWindow();
	const doc = win.document;
	return new Promise((resolve, reject) => {
		const existing = doc.querySelector(`link[data-monaco-css="true"], link[href="${url}"]`);
		if (existing) {
			resolve();
			return;
		}
		const link = doc.createElement('link');
		link.rel = 'stylesheet';
		link.dataset.monacoCss = 'true';
		link.href = url;
		link.onload = () => resolve();
		link.onerror = () => {
			link.remove();
			reject(new Error(`加载 Monaco CSS 失败: ${url}`));
		};
		doc.head.appendChild(link);
	});
};

const loadMonacoScript = (url) => {
	const win = getGlobalWindow();
	const doc = win.document;
	return new Promise((resolve, reject) => {
		if (getMonacoAmdLoader()) {
			resolve();
			return;
		}
		const existing = doc.querySelector(`script[data-monaco-loader="true"], script[src="${url}"]`);
		if (existing) {
			existing.addEventListener('load', () => resolve(), { once: true });
			existing.addEventListener('error', () => reject(new Error(`加载 Monaco loader 失败: ${url}`)), { once: true });
			return;
		}
		const script = doc.createElement('script');
		script.dataset.monacoLoader = 'true';
		script.async = true;
		script.src = url;
		script.onload = () => resolve();
		script.onerror = () => {
			script.remove();
			reject(new Error(`加载 Monaco loader 失败: ${url}`));
		};
		doc.head.appendChild(script);
	});
};

let monacoAssetsPromise = null;

const loadMonacoAssets = () => {
	if (monacoAssetsPromise) {
		return monacoAssetsPromise;
	}
	const cssUrl = resolveRuntimeAssetUrl(monacoAssetUrls.css);
	const loaderUrl = resolveRuntimeAssetUrl(monacoAssetUrls.loader);
	monacoAssetsPromise = Promise.all([
		loadMonacoStyleSheet(cssUrl),
		loadMonacoScript(loaderUrl),
	]).catch((err) => {
		monacoAssetsPromise = null;
		throw err;
	});
	return monacoAssetsPromise;
};

const ensureMonacoRuntime = (() => {
	let monacoLoadPromise = null;
	return async () => {
		const existing = getMonacoRuntime();
		if (existing) {
			return existing;
		}
		if (monacoLoadPromise) {
			return monacoLoadPromise;
		}
		monacoLoadPromise = (async () => {
			await loadMonacoAssets();
			const amdRequire = getMonacoAmdLoader();
			if (!amdRequire) {
				throw new Error('Monaco AMD 加载器不可用');
			}
			configureMonacoEnvironment();
			const nlsLanguage = resolveMonacoNlsLanguage();
			const monacoLoaderConfig = {
				paths: { vs: getMonacoVsBaseUrl() },
			};
			if (nlsLanguage) {
				monacoLoaderConfig['vs/nls'] = { availableLanguages: { '*': getMonacoNlsModuleLanguage(nlsLanguage) } };
			}
			amdRequire.config(monacoLoaderConfig);
			return await new Promise((resolve, reject) => {
				amdRequire([
					'vs/editor/editor.main',
				], () => {
					const monaco = getMonacoRuntime();
					if (monaco) {
						configureMonacoLanguageDefaults(monaco);
						resolve(monaco);
						return;
					}
					reject(new Error('Monaco 已加载, 但运行时不可用'));
				}, (err) => {
					reject(err || new Error('加载 Monaco 运行时失败'));
				});
			});
		})();
		try {
			return await monacoLoadPromise;
		} catch (error) {
			monacoLoadPromise = null;
			throw error;
		}
	};
})();

const getReadableErrorMessage = (error, fallback = 'Unknown error') => {
	if (!error) {
		return fallback;
	}
	if (typeof error === 'string') {
		const text = error.trim();
		return text || fallback;
	}
	if (typeof error?.message === 'string') {
		const text = error.message.trim();
		if (text && text !== '[object Event]') {
			return text;
		}
	}
	const eventType = typeof error?.type === 'string' ? error.type.trim() : '';
	const targetSrc = typeof error?.target?.src === 'string' ? error.target.src.trim() : '';
	if (eventType || targetSrc) {
		const details = [];
		if (eventType) {
			details.push(`type=${eventType}`);
		}
		if (targetSrc) {
			details.push(`src=${targetSrc}`);
		}
		return `Resource load failed${details.length ? ` (${details.join(', ')})` : ''}`;
	}
	const text = String(error).trim();
	if (!text || text === '[object Event]') {
		return fallback;
	}
	return text;
};

const buildModalHeaderNode = ({ title, closeId = '', titleId = '' } = {}) => {
	const header = document.createElement('div');
	header.className = 'modal-header';

	const titleNode = document.createElement('span');
	titleNode.className = 'modal-title';
	titleNode.textContent = title || '';
	if (titleId) {
		titleNode.id = titleId;
	}

	const closeButton = document.createElement('button');
	closeButton.className = 'modal-close';
	closeButton.type = 'button';
	closeButton.textContent = '×';
	if (closeId) {
		closeButton.id = closeId;
	}

	header.append(titleNode, closeButton);
	return header;
};

const buildFieldGroupNode = ({ label, content, className = '' } = {}) => {
	const group = document.createElement('div');
	group.className = ['field-group', className].filter(Boolean).join(' ');
	if (label !== undefined) {
		const labelNode = document.createElement('span');
		labelNode.textContent = label || '';
		group.appendChild(labelNode);
	}
	if (content instanceof Node) {
		group.appendChild(content);
	}
	return group;
};

const buildModalActionsNode = ({ id = '', className = '', content } = {}) => {
	const actions = document.createElement('div');
	actions.className = ['modal-actions', className].filter(Boolean).join(' ');
	if (id) {
		actions.id = id;
	}
	if (Array.isArray(content)) {
		actions.append(...content);
	}
	return actions;
};

const fileEditorModal = document.createElement('div');
fileEditorModal.id = 'fileEditorModal';
fileEditorModal.className = 'modal-overlay';

const fileEditorCard = document.createElement('div');
fileEditorCard.className = 'modal-card file-editor-modal-card';

const fileEditorForm = document.createElement('form');
fileEditorForm.id = 'fileEditorForm';
fileEditorForm.className = 'modal-form file-editor-form';

const fileEditorMonaco = document.createElement('div');
fileEditorMonaco.id = 'fileEditorMonaco';
fileEditorMonaco.className = 'file-editor-monaco hidden';

const fileEditorStatus = document.createElement('span');
fileEditorStatus.id = 'fileEditorStatus';
fileEditorStatus.ariaLive = 'polite';

const fileEditorToggleDiff = document.createElement('button');
fileEditorToggleDiff.className = 'btn';
fileEditorToggleDiff.id = 'fileEditorToggleDiff';
fileEditorToggleDiff.type = 'button';
fileEditorToggleDiff.textContent = 'DIFF';

const controlsDivider = document.createElement('span');
controlsDivider.className = 'controls-divider';
controlsDivider.ariaHidden = 'true';
controlsDivider.textContent = '|';

const fileEditorCancel = document.createElement('button');
fileEditorCancel.className = 'btn';
fileEditorCancel.id = 'fileEditorCancel';
fileEditorCancel.type = 'button';
fileEditorCancel.textContent = 'CANCEL';

const fileEditorSave = document.createElement('button');
fileEditorSave.className = 'btn btn-start';
fileEditorSave.type = 'submit';
fileEditorSave.textContent = 'SAVE';

fileEditorForm.append(
	buildFieldGroupNode({ content: fileEditorMonaco }),
	buildModalActionsNode({
		content: [fileEditorStatus, fileEditorToggleDiff, controlsDivider, fileEditorCancel, fileEditorSave],
	}),
);
fileEditorCard.append(buildModalHeaderNode({ title: 'EDIT FILE', closeId: 'fileEditorClose', titleId: 'fileEditorTitle' }), fileEditorForm);
fileEditorModal.appendChild(fileEditorCard);
mainModalOverlay.appendChild(fileEditorModal);

const dom = {
	fileEditorModal: document.getElementById('fileEditorModal'),
	fileEditorForm: document.getElementById('fileEditorForm'),
	fileEditorClose: document.getElementById('fileEditorClose'),
	fileEditorCancel: document.getElementById('fileEditorCancel'),
	fileEditorToggleDiff: document.getElementById('fileEditorToggleDiff'),
	fileEditorTitle: document.getElementById('fileEditorTitle'),
	fileEditorStatus: document.getElementById('fileEditorStatus'),
	fileEditorMonaco: document.getElementById('fileEditorMonaco'),
	fileEditorActions: document.querySelector('#fileEditorForm .modal-actions'),
};

const editorState = {
    fileEditorModalCloseTimer: null,
    editingFilePath: '',
    originalFileContent: '',
    fileEditorMonacoInitSeq: 0,
    fileEditorOpSeq: 0,
    fileEditorLastError: '',
    fileEditorSaving: false,
	fileEditorSaveAbortController: null,
	allowLargeFileRead: false,
	fileEditorKnownSizeBytes: 0,
    fileEditorViewMode: 'edit',
    fileEditorStatusMode: 'idle',
    fileEditorBaselineLines: 0,
    fileEditorBaselineBytes: 0,
    fileEditorContentLoaded: false,
    fileEditorBaselineVersionId: 0,
    fileEditorCurrentMeasure: null,
	pendingInitialContent: null,
	fileEditorMetricsTimer: null,
	fileEditorMeasureTimer: null,
	fileEditorMeasureIdleId: null,
	fileEditorSuccessTimer: null,
	monacoEditor: null,
	monacoDiffEditor: null,
	monacoOriginalModel: null,
	monacoModel: null,
    monacoModelChangeDisposable: null,
    monacoPreloadPromise: null,
    onRequestRefreshFiles: null,
    isBound: false,
};

const getFileEditorText = () => {
    // In diff mode, monacoEditor is disposed; monacoModel still holds modified content.
    if (editorState.monacoModel && typeof editorState.monacoModel.getValue === 'function') {
        return editorState.monacoModel.getValue() || '';
    }
    if (editorState.monacoEditor && typeof editorState.monacoEditor.getValue === 'function') {
        return editorState.monacoEditor.getValue() || '';
    }
    return editorState.originalFileContent || '';
};

const loadMonaco = async () => {
    return await ensureMonacoRuntime();
};

const preloadMonaco = () => {
    if (editorState.monacoPreloadPromise) {
        return editorState.monacoPreloadPromise;
    }
    editorState.monacoPreloadPromise = loadMonaco().then((monaco) => {
        try {
            // Warm up a tiny model to reduce first-open jank.
            const uri = monaco.Uri.parse('inmemory://IpacPanel/__warmup__.txt');
            const model = monaco.editor.createModel('', undefined, uri);
            model.dispose();
        } catch (_) {}
        return monaco;
    }).catch((err) => {
        editorState.monacoPreloadPromise = null;
        console.warn('[模块] Monaco 预加载失败:', err);
        return null;
    });
    return editorState.monacoPreloadPromise;
};

const createFileLikeUri = (monaco, pathOrName, variant) => {
	const raw = String(pathOrName || 'file').trim();
	const normalized = raw.replace(/\\/g, '/').replace(/^\/+/, '');
	const safePath = normalized
		.split('/')
		.filter(Boolean)
		.map((seg) => encodeURIComponent(seg))
		.join('/');
	const query = variant ? `?${encodeURIComponent(variant)}` : '';
	return monaco.Uri.parse(`file:///${safePath || 'file'}${query}`);
};


const setFileEditorStatus = (text, options = {}) => {
    if (!dom.fileEditorStatus) return;
    const message = String(text || '').trim();
    dom.fileEditorStatus.textContent = message;
    dom.fileEditorStatus.classList.toggle('error', !!options.error);
};

const getUtf8ByteLength = (text) => {
    try {
        return new TextEncoder().encode(String(text || '')).length;
    } catch (_) {
        return new Blob([String(text || '')]).size;
    }
};

const LARGE_TEXT_THRESHOLD_BYTES = 1024 * 1024;
const DIFF_INLINE_MAX_BYTES = 5 * 1024 * 1024;
const DIFF_DISABLE_MAX_FILE_SIZE_MB = 20;
const DIFF_MAX_COMPUTATION_TIME_MS = 1000;

const resolveFileEditorWordWrap = () => {
    const size = editorState.fileEditorKnownSizeBytes || editorState.fileEditorBaselineBytes || 0;
    return size > LARGE_TEXT_THRESHOLD_BYTES ? 'off' : 'on';
};

const applyFileEditorWordWrap = () => {
    const wordWrap = resolveFileEditorWordWrap();
    try {
        editorState.monacoEditor?.updateOptions?.({ wordWrap });
    } catch (_) {}
    try {
        editorState.monacoDiffEditor?.updateOptions?.({ diffWordWrap: wordWrap });
    } catch (_) {}
};

const measureCurrentModelExact = () => {
    const model = editorState.monacoModel;
    if (!model || typeof model.getValue !== 'function') {
        return null;
    }
    const text = model.getValue() || '';
    const measure = {
        versionId: typeof model.getAlternativeVersionId === 'function' ? model.getAlternativeVersionId() : null,
        // An empty model reports one line in Monaco; keep the display at 0 for empty text.
        lines: text ? (typeof model.getLineCount === 'function' ? model.getLineCount() : text.split('\n').length) : 0,
        bytes: getUtf8ByteLength(text),
    };
    editorState.fileEditorCurrentMeasure = measure;
    return measure;
};

const cancelScheduledFileEditorMeasure = () => {
    editorState.fileEditorMeasureTimer = clearTimer(editorState.fileEditorMeasureTimer);
    const win = typeof window !== 'undefined' ? window : null;
    if (editorState.fileEditorMeasureIdleId != null) {
        try {
            win?.cancelIdleCallback?.(editorState.fileEditorMeasureIdleId);
        } catch (_) {}
        editorState.fileEditorMeasureIdleId = null;
    }
};

// Exact byte counts read the whole text, so only measure once typing pauses (idle callback)
// or when saving, never inside the synchronous status render.
const scheduleFileEditorExactMeasure = () => {
    cancelScheduledFileEditorMeasure();
    const runMeasure = () => {
        editorState.fileEditorMeasureTimer = null;
        editorState.fileEditorMeasureIdleId = null;
        measureCurrentModelExact();
        if (editorState.fileEditorStatusMode === 'ready') {
            renderFileEditorMetricsStatus();
        }
    };
    const win = typeof window !== 'undefined' ? window : null;
    if (win && typeof win.requestIdleCallback === 'function') {
        editorState.fileEditorMeasureIdleId = win.requestIdleCallback(runMeasure, { timeout: 800 });
        return;
    }
    editorState.fileEditorMeasureTimer = setTimeout(runMeasure, 300);
};

const renderFileEditorMetricsStatus = () => {
    if (editorState.fileEditorStatusMode !== 'ready') {
        return;
    }
    const model = editorState.monacoModel;
    if (!model) {
        return;
    }
    const fromLines = editorState.fileEditorBaselineLines || 0;
    const fromBytes = editorState.fileEditorBaselineBytes || 0;
    const versionId = typeof model.getAlternativeVersionId === 'function' ? model.getAlternativeVersionId() : null;
    const measure = editorState.fileEditorCurrentMeasure;
    let currentLines;
    let currentBytes;
    if (versionId != null && versionId === editorState.fileEditorBaselineVersionId) {
        currentLines = fromLines;
        currentBytes = fromBytes;
    } else if (measure && versionId != null && measure.versionId === versionId) {
        currentLines = measure.lines;
        currentBytes = measure.bytes;
    } else {
        // Cheap estimate until the idle exact measure lands; UTF-16 length undercounts non-ASCII.
        const valueLength = typeof model.getValueLength === 'function' ? model.getValueLength() : null;
        currentLines = valueLength === 0 ? 0 : (typeof model.getLineCount === 'function' ? model.getLineCount() : fromLines);
        currentBytes = valueLength != null ? valueLength : fromBytes;
    }
    setFileEditorStatus(`[${fromLines} Line / ${formatFileSize(fromBytes)}] -> [${currentLines} Line / ${formatFileSize(currentBytes)}]`);
};

const scheduleFileEditorMetricsStatus = () => {
    editorState.fileEditorMetricsTimer = clearTimer(editorState.fileEditorMetricsTimer);
    cancelScheduledFileEditorMeasure();
    editorState.fileEditorMetricsTimer = setTimeout(() => {
        editorState.fileEditorMetricsTimer = null;
        renderFileEditorMetricsStatus();
        scheduleFileEditorExactMeasure();
	}, DEFAULT_UI_REFRESH_INTERVAL_MS);
};

const setFileEditorStatusMode = (mode, message = '') => {
    editorState.fileEditorStatusMode = mode || 'idle';
    if (editorState.fileEditorStatusMode === 'ready') {
        renderFileEditorMetricsStatus();
        return;
    }
    if (!message) {
        setFileEditorStatus('');
        return;
    }
    setFileEditorStatus(message, { error: editorState.fileEditorStatusMode === 'error' });
};

const showFileEditorSaveSuccess = () => {
    editorState.fileEditorSuccessTimer = clearTimer(editorState.fileEditorSuccessTimer);
    setFileEditorStatusMode('success', '保存成功');
    editorState.fileEditorSuccessTimer = setTimeout(() => {
        editorState.fileEditorSuccessTimer = null;
        if (!dom.fileEditorModal || dom.fileEditorModal.style.display === 'none') {
            return;
        }
        if (editorState.fileEditorStatusMode !== 'success') {
            return;
        }
        setFileEditorStatusMode('ready');
    }, 1000);
};

const setFileEditorMode = () => {
    dom.fileEditorMonaco.classList.remove('hidden');
};

const disposeMonacoEditor = () => {
	try {
		editorState.monacoModelChangeDisposable?.dispose?.();
	} catch (_) {}
	editorState.monacoModelChangeDisposable = null;
    try {
        editorState.monacoEditor?.dispose?.();
    } catch (_) {}
    editorState.monacoEditor = null;
    try {
        editorState.monacoDiffEditor?.dispose?.();
    } catch (_) {}
    editorState.monacoDiffEditor = null;
    try {
        editorState.monacoModel?.dispose?.();
    } catch (_) {}
    editorState.monacoModel = null;
    try {
        editorState.monacoOriginalModel?.dispose?.();
    } catch (_) {}
    editorState.monacoOriginalModel = null;
};

const applyInitialContentToModel = (content) => {
    const text = String(content ?? '');
    if (!editorState.monacoModel || typeof editorState.monacoModel.setValue !== 'function') {
        editorState.pendingInitialContent = text;
        return;
    }
    editorState.monacoModel.setValue(text);
};

const setEditorContentLoaded = (loaded, message) => {
    editorState.fileEditorContentLoaded = !!loaded;
    if (!loaded) {
        setFileEditorStatusMode('loading', message || 'LOADING...');
        return;
    }
    setFileEditorStatusMode('ready');
};

const applyFileEditorBaseline = (text, lines, bytes, versionId) => {
    const value = String(text ?? '');
    editorState.originalFileContent = value;
    editorState.fileEditorBaselineLines = lines != null ? lines : (value ? value.split('\n').length : 0);
    editorState.fileEditorBaselineBytes = bytes != null ? bytes : getUtf8ByteLength(value);
    editorState.fileEditorBaselineVersionId = versionId != null ? versionId : 0;
    editorState.fileEditorCurrentMeasure = {
        versionId: editorState.fileEditorBaselineVersionId,
        lines: editorState.fileEditorBaselineLines,
        bytes: editorState.fileEditorBaselineBytes,
    };
};

// Single baseline sync straight from the model: O(1) line count; `text`/`bytes` can be precomputed
// by the caller (save path) so no extra full read or encode happens here.
const syncFileEditorBaselineFromModel = (text, bytes) => {
    const model = editorState.monacoModel;
    const value = text != null
        ? String(text)
        : (model && typeof model.getValue === 'function' ? (model.getValue() || '') : getFileEditorText());
    applyFileEditorBaseline(
        value,
        model && value && typeof model.getLineCount === 'function' ? model.getLineCount() : null,
        bytes != null ? bytes : getUtf8ByteLength(value),
        model && typeof model.getAlternativeVersionId === 'function' ? model.getAlternativeVersionId() : null,
    );
};

const loadFileContentIntoEditor = async (path, name, opSeq) => {
	const instanceName = state.currentInstanceName;
	if (!instanceName || !path) {
		return;
	}
	try {
		const fileResult = await readFileContent(instanceName, path, { allowLarge: editorState.allowLargeFileRead === true });
        if (opSeq !== editorState.fileEditorOpSeq) return;
		if (!fileResult.ok || !fileResult.data) {
			editorState.fileEditorLastError = fileResult.error || '读取文件失败';
			if (!fileResult.unauthorized) {
				await showAlert(`读取文件失败: ${editorState.fileEditorLastError}`, { title: 'ERROR', tone: 'danger' });
			}
			setFileEditorStatusMode('error', `加载失败: ${editorState.fileEditorLastError}`);
			return;
		}
		const file = fileResult.data;

        const fileContent = file.content || '';
        // `file.size` is the exact on-disk byte length from the response header, so no re-encode is needed.
        const fileBytes = typeof file.size === 'number' ? file.size : null;
        editorState.editingFilePath = file.path || path;
        if (fileBytes != null) {
            editorState.fileEditorKnownSizeBytes = fileBytes;
        }
        applyInitialContentToModel(fileContent);
        // Monaco may already be up (content arrived after the editor was created): the model then
        // holds the text, so sync the baseline once from it. Otherwise defer baseline to the create path.
        if (editorState.monacoModel) {
            syncFileEditorBaselineFromModel(fileContent, fileBytes != null ? fileBytes : undefined);
            setFileEditorModelChangeHandler();
        } else {
            applyFileEditorBaseline(fileContent, null, fileBytes, 0);
        }
        applyFileEditorWordWrap();
        try {
            editorState.monacoEditor?.updateOptions?.({ readOnly: false });
        } catch (_) {}
        setEditorContentLoaded(true);
	} catch (error) {
        if (opSeq !== editorState.fileEditorOpSeq) return;
		editorState.fileEditorLastError = getReadableErrorMessage(error, 'Failed to load file content');
		setFileEditorStatusMode('error', `加载失败: ${editorState.fileEditorLastError}`);
	}
};

const updateFileEditorToggleDiffButton = () => {
    if (!dom.fileEditorToggleDiff) return;
    const mode = editorState.fileEditorViewMode || 'edit';
    dom.fileEditorToggleDiff.textContent = mode === 'diff' ? 'EDIT' : 'DIFF';
};

const setFileEditorViewMode = (mode) => {
    editorState.fileEditorViewMode = mode === 'diff' ? 'diff' : 'edit';
    updateFileEditorToggleDiffButton();
};

const setFileEditorModelChangeHandler = () => {
    try {
        editorState.monacoModelChangeDisposable?.dispose?.();
    } catch (_) {}
    editorState.monacoModelChangeDisposable = null;
    if (!editorState.monacoModel?.onDidChangeContent) {
        return;
    }
    editorState.monacoModelChangeDisposable = editorState.monacoModel.onDidChangeContent(() => {
        if (editorState.fileEditorStatusMode === 'saving' || editorState.fileEditorStatusMode === 'loading') {
            return;
        }
        if (editorState.fileEditorStatusMode === 'error') {
            editorState.fileEditorStatusMode = 'ready';
        }
        scheduleFileEditorMetricsStatus();
    });
};

const focusCurrentFileEditor = () => {
    if (editorState.fileEditorViewMode === 'diff') {
        editorState.monacoDiffEditor?.getModifiedEditor?.()?.focus?.();
        return;
    }
    editorState.monacoEditor?.focus?.();
};

const saveFileEditorContent = async (options = {}) => {
	const { closeOnSuccess = false, refreshFileList = false } = options;
	const instanceName = state.currentInstanceName;
	if (!instanceName) {
		return false;
	}
    if (editorState.fileEditorSaving) {
        return false;
    }
	if (!editorState.fileEditorContentLoaded) {
		return false;
	}
	if (!editorState.monacoModel || typeof editorState.monacoModel.getValue !== 'function') {
		console.warn('[控制台页] Monaco 尚未就绪, 无法保存');
		return false;
	}

    const path = editorState.editingFilePath;
    const content = getFileEditorText();
    if (!path) {
        return false;
    }
    // Measure once here; the same byte length drives the >9MB chunked-upload decision below.
    const saveByteLength = getUtf8ByteLength(content);
    // Freeze version/line metadata now so edits made while the request is in flight stay dirty.
    const saveVersionId = typeof editorState.monacoModel.getAlternativeVersionId === 'function'
        ? editorState.monacoModel.getAlternativeVersionId()
        : null;
    const saveLineCount = content && typeof editorState.monacoModel.getLineCount === 'function'
        ? editorState.monacoModel.getLineCount()
        : (content ? null : 0);

    editorState.fileEditorSaving = true;
    const saveAbortController = new AbortController();
    editorState.fileEditorSaveAbortController = saveAbortController;
    setFileEditorStatusMode('saving', '正在保存...');
	try {
		const result = await saveFileContentAdaptive(instanceName, path, content, { signal: saveAbortController.signal, byteLength: saveByteLength });
		if (!result.ok) {
			const message = result.error || 'Unknown error';
			if (message === 'aborted') {
				setFileEditorStatusMode('error', '保存已取消');
				return false;
			}
			setFileEditorStatusMode('error', `保存失败: ${message}`);
			return false;
		}
	} catch (error) {
		if (error && error.name === 'AbortError') {
			setFileEditorStatusMode('error', '保存已取消');
			return false;
		}
		const message = getReadableErrorMessage(error, 'Failed to save file content');
		setFileEditorStatusMode('error', `保存失败: ${message}`);
		return false;
	} finally {
        if (editorState.fileEditorSaveAbortController === saveAbortController) {
            editorState.fileEditorSaveAbortController = null;
        }
        editorState.fileEditorSaving = false;
    }

	applyFileEditorBaseline(content, saveLineCount, saveByteLength, saveVersionId);
	editorState.fileEditorKnownSizeBytes = saveByteLength;
	// Keep diff view in sync: after save, original should match modified.
	try {
		editorState.monacoOriginalModel?.setValue?.(content);
	} catch (_) {}
	if (refreshFileList && typeof editorState.onRequestRefreshFiles === 'function') {
		await editorState.onRequestRefreshFiles();
	}
	showFileEditorSaveSuccess();
	if (closeOnSuccess) {
		closeFileEditorModal();
    }
    return true;
};

const bindFileEditorSaveCommands = (monaco, editorInstance) => {
    if (!editorInstance || typeof editorInstance.addCommand !== 'function') return;
    editorInstance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, async () => {
        await saveFileEditorContent({ closeOnSuccess: false, refreshFileList: false });
    });
    editorInstance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyMod.Shift | monaco.KeyCode.KeyS, async () => {
        await saveFileEditorContent({ closeOnSuccess: false, refreshFileList: false });
    });
};

const applyFileEditorViewMode = async (mode) => {
    if (!editorState.monacoModel) {
        return;
    }
    const monaco = getMonacoRuntime();
    if (!monaco || !monaco.editor) {
        return;
    }
    if (!dom.fileEditorMonaco) {
        return;
    }

    const nextMode = mode === 'diff' ? 'diff' : 'edit';
    if (nextMode === editorState.fileEditorViewMode) {
        return;
    }

    const wordWrap = resolveFileEditorWordWrap();
    const diffTooLarge = (editorState.fileEditorKnownSizeBytes || editorState.fileEditorBaselineBytes || 0) > DIFF_INLINE_MAX_BYTES;

    if (nextMode === 'diff') {
        if (!editorState.monacoOriginalModel) {
            const uri = createFileLikeUri(monaco, editorState.editingFilePath || 'file', 'original');
            editorState.monacoOriginalModel = monaco.editor.createModel(editorState.originalFileContent || '', undefined, uri);
        }

        try {
            editorState.monacoEditor?.dispose?.();
        } catch (_) {}
        editorState.monacoEditor = null;
		dom.fileEditorMonaco.replaceChildren();

        editorState.monacoDiffEditor = monaco.editor.createDiffEditor(dom.fileEditorMonaco, {
            automaticLayout: true,
            renderSideBySide: !diffTooLarge,
            readOnly: false,
            scrollBeyondLastLine: false,
            minimap: { enabled: false },
            fontFamily: `"JetBrains Mono", "JetBrains Maple Mono Regular", "JetBrains Maple Mono"`,
            fontSize: 12,
            lineHeight: 18,
            diffWordWrap: wordWrap,
            renderWhitespace: 'selection',
            originalEditable: false,
            maxComputationTime: DIFF_MAX_COMPUTATION_TIME_MS,
            maxFileSize: DIFF_DISABLE_MAX_FILE_SIZE_MB,
        });
        editorState.monacoDiffEditor.setModel({
            original: editorState.monacoOriginalModel,
            modified: editorState.monacoModel,
        });

        bindFileEditorSaveCommands(monaco, editorState.monacoDiffEditor.getModifiedEditor());
        setFileEditorViewMode('diff');
        requestAnimationFrame(() => {
            editorState.monacoDiffEditor?.layout?.();
            focusCurrentFileEditor();
        });
        return;
    }

    try {
        editorState.monacoDiffEditor?.dispose?.();
    } catch (_) {}
    editorState.monacoDiffEditor = null;
	dom.fileEditorMonaco.replaceChildren();

    editorState.monacoEditor = monaco.editor.create(dom.fileEditorMonaco, {
        model: editorState.monacoModel,
        automaticLayout: true,
        scrollBeyondLastLine: false,
        minimap: { enabled: false },
        fontFamily: `"JetBrains Mono", "JetBrains Maple Mono Regular", "JetBrains Maple Mono"`,
        fontSize: 12,
        lineHeight: 18,
        tabSize: 4,
        insertSpaces: false,
        wordWrap,
        renderWhitespace: 'selection',
        roundedSelection: false,
        scrollbar: { verticalScrollbarSize: 10, horizontalScrollbarSize: 10 },
        theme: 'vs-dark',
    });
    bindFileEditorSaveCommands(monaco, editorState.monacoEditor);
    setFileEditorModelChangeHandler();
    setFileEditorViewMode('edit');
    requestAnimationFrame(() => {
        editorState.monacoEditor?.layout?.();
        focusCurrentFileEditor();
    });
};

// O(1): compare Monaco's alternative version id against the version captured at load/save.
// Falls back to a full text compare only when the model exposes no version id.
const isFileEditorDirty = () => {
    const model = editorState.monacoModel;
    if (model && typeof model.getAlternativeVersionId === 'function') {
        return model.getAlternativeVersionId() !== editorState.fileEditorBaselineVersionId;
    }
    return getFileEditorText() !== (editorState.originalFileContent || '');
};

const confirmCloseDirtyFileEditor = async () => {
    if (!isFileEditorDirty()) {
        return true;
    }
    return await showConfirm('当前内容尚未保存, 确定离开吗?', {
        title: 'CONFIRM',
        okText: 'OK',
        cancelText: 'CANCEL',
        tone: 'warning',
    });
};

const closeFileEditorModal = () => {
    if (!dom.fileEditorModal) return;
    if (editorState.fileEditorSaveAbortController) {
        editorState.fileEditorSaveAbortController.abort();
        editorState.fileEditorSaveAbortController = null;
    }
    editorState.fileEditorMonacoInitSeq += 1;
    editorState.fileEditorOpSeq += 1;
    editorState.fileEditorMetricsTimer = clearTimer(editorState.fileEditorMetricsTimer);
    editorState.fileEditorSuccessTimer = clearTimer(editorState.fileEditorSuccessTimer);
    cancelScheduledFileEditorMeasure();
    // Dispose only this modal's editor/model; Monaco's worker pool stays warm for the next open.
    disposeMonacoEditor();
    editorState.fileEditorBaselineLines = 0;
    editorState.fileEditorBaselineBytes = 0;
    editorState.fileEditorBaselineVersionId = 0;
    editorState.fileEditorCurrentMeasure = null;
    editorState.fileEditorKnownSizeBytes = 0;
    editorState.fileEditorContentLoaded = false;
	editorState.allowLargeFileRead = false;
    editorState.pendingInitialContent = null;
    editorState.fileEditorViewMode = 'edit';
    setFileEditorStatusMode('idle', '');
    updateFileEditorToggleDiffButton();
    editorState.fileEditorModalCloseTimer = closeAnimatedModal(dom.fileEditorModal, editorState.fileEditorModalCloseTimer, () => {
        editorState.fileEditorModalCloseTimer = null;
        editorState.editingFilePath = '';
        editorState.originalFileContent = '';
    });
};

const openFileEditorModal = (file) => {
    if (!dom.fileEditorModal || !dom.fileEditorTitle) return;
	editorState.fileEditorOpSeq += 1;
	const opSeq = editorState.fileEditorOpSeq;
	editorState.fileEditorMetricsTimer = clearTimer(editorState.fileEditorMetricsTimer);
	editorState.fileEditorSuccessTimer = clearTimer(editorState.fileEditorSuccessTimer);
	editorState.fileEditorModalCloseTimer = clearTimer(editorState.fileEditorModalCloseTimer);
	cancelScheduledFileEditorMeasure();
	const openPath = file && file.path ? file.path : '';
	const openName = file && file.name ? file.name : '';
	const hasInlineContent = file && typeof file.content === 'string';
	editorState.allowLargeFileRead = file && file.allowLarge === true;
	editorState.fileEditorKnownSizeBytes = file && Number.isFinite(Number(file.size)) ? Math.max(0, Number(file.size)) : 0;
    editorState.editingFilePath = openPath;
    applyFileEditorBaseline(hasInlineContent ? (file.content || '') : '', null, null, 0);
    editorState.pendingInitialContent = null;
    editorState.fileEditorContentLoaded = hasInlineContent;
    editorState.fileEditorViewMode = 'edit';
    dom.fileEditorTitle.innerText = openName || 'Editor';
    setFileEditorMode();
    setEditorContentLoaded(hasInlineContent, '正在读取文件...');
    updateFileEditorToggleDiffButton();
    openAnimatedModal(dom.fileEditorModal);

    editorState.fileEditorMonacoInitSeq += 1;
    const seq = editorState.fileEditorMonacoInitSeq;
    const fileName = openName || '';
    const fileContent = hasInlineContent ? (file.content || '') : '';
    const filePath = openPath || '';

    // Fire network request immediately; Monaco init happens in parallel.
    if (!hasInlineContent && filePath) {
        loadFileContentIntoEditor(filePath, fileName, opSeq);
    }

    window.setTimeout(async () => {
        if (opSeq !== editorState.fileEditorOpSeq) return;
        if (seq !== editorState.fileEditorMonacoInitSeq) return;
        if (!dom.fileEditorModal || dom.fileEditorModal.style.display === 'none') return;
        if (!dom.fileEditorMonaco) return;
        try {
            const monaco = await loadMonaco();
            if (seq !== editorState.fileEditorMonacoInitSeq) return;
            if (opSeq !== editorState.fileEditorOpSeq) return;
            if (!dom.fileEditorModal || dom.fileEditorModal.style.display === 'none') return;

            disposeMonacoEditor();
            const uri = createFileLikeUri(monaco, filePath || fileName);
            const initialText = editorState.pendingInitialContent != null ? editorState.pendingInitialContent : fileContent;
            editorState.monacoModel = monaco.editor.createModel(initialText, undefined, uri);
            // The open/load path already measured this exact text, so only the version id moves here.
            if (initialText === editorState.originalFileContent) {
                const versionId = typeof editorState.monacoModel.getAlternativeVersionId === 'function'
                    ? editorState.monacoModel.getAlternativeVersionId()
                    : null;
                if (versionId != null) {
                    editorState.fileEditorBaselineVersionId = versionId;
                    if (editorState.fileEditorCurrentMeasure) {
                        editorState.fileEditorCurrentMeasure.versionId = versionId;
                    }
                }
            } else {
                syncFileEditorBaselineFromModel();
            }
            editorState.monacoEditor = monaco.editor.create(dom.fileEditorMonaco, {
                model: editorState.monacoModel,
                automaticLayout: true,
                readOnly: !editorState.fileEditorContentLoaded,
                scrollBeyondLastLine: false,
                minimap: { enabled: false },
                fontFamily: `"JetBrains Mono", "JetBrains Maple Mono Regular", "JetBrains Maple Mono"`,
                fontSize: 12,
                lineHeight: 18,
                tabSize: 4,
                insertSpaces: false,
                wordWrap: resolveFileEditorWordWrap(),
                renderWhitespace: 'selection',
                roundedSelection: false,
                scrollbar: { verticalScrollbarSize: 10, horizontalScrollbarSize: 10 },
                theme: 'vs-dark',
            });

            if (editorState.fileEditorContentLoaded) {
                setFileEditorStatusMode('ready');
                setFileEditorModelChangeHandler();
            }
            setFileEditorViewMode('edit');
            bindFileEditorSaveCommands(monaco, editorState.monacoEditor);

			requestAnimationFrame(() => {
				editorState.monacoEditor?.layout?.();
				focusCurrentFileEditor();
			});
		} catch (error) {
			editorState.fileEditorLastError = getReadableErrorMessage(error, 'Failed to initialize Monaco editor');
			setFileEditorStatusMode('error', `加载失败: ${editorState.fileEditorLastError}`);
		}
	}, 0);
};

const tryCloseFileEditorModal = async () => {
    if (!await confirmCloseDirtyFileEditor()) {
        return false;
    }
    closeFileEditorModal();
    return true;
};

const hasUnsavedFileEditorChanges = () => {
    if (!dom.fileEditorModal || dom.fileEditorModal.style.display === 'none') {
        return false;
    }
    return isFileEditorDirty();
};

const bindModalEvents = () => {
    if (editorState.isBound) {
        return;
    }
    editorState.isBound = true;

    if (dom.fileEditorClose) {
        dom.fileEditorClose.onclick = () => void tryCloseFileEditorModal();
    }
    if (dom.fileEditorCancel) {
        dom.fileEditorCancel.onclick = () => void tryCloseFileEditorModal();
    }
	if (dom.fileEditorForm) {
		dom.fileEditorForm.onsubmit = async (event) => {
			event.preventDefault();
			await withActionsDisabled(dom.fileEditorActions, async () => {
				await saveFileEditorContent({ closeOnSuccess: true, refreshFileList: true });
			});
		};
	}
    if (dom.fileEditorToggleDiff) {
        dom.fileEditorToggleDiff.onclick = async () => {
            if (!editorState.fileEditorContentLoaded) {
                return;
            }
            if (!editorState.monacoModel) {
                return;
            }
            const nextMode = editorState.fileEditorViewMode === 'diff' ? 'edit' : 'diff';
            await applyFileEditorViewMode(nextMode);
        };
    }
};

export const bootFileEditorModal = (options = {}) => {
    editorState.onRequestRefreshFiles = options.onRequestRefreshFiles || null;
    bindModalEvents();
    return {
        open: openFileEditorModal,
        close: closeFileEditorModal,
        tryClose: tryCloseFileEditorModal,
        hasUnsavedChanges: hasUnsavedFileEditorChanges,
        preload: preloadMonaco,
    };
};
