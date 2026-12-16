export const createStoreBase = ({ getSnapshot, start, label }) => {
	const listeners = new Set();
	const readyWaiters = new Set();

	const emit = (extra) => {
		const snapshot = getSnapshot();
		if (snapshot.ready && readyWaiters.size > 0) {
			readyWaiters.forEach((waiter) => waiter.resolve(snapshot));
			readyWaiters.clear();
		}
		listeners.forEach((listener) => {
			try {
				listener(snapshot, extra);
			} catch (error) {
				console.error(label, error);
			}
		});
	};

	const rejectReadyWaiters = (error) => {
		readyWaiters.forEach((waiter) => waiter.reject(error));
		readyWaiters.clear();
	};

	const subscribe = (listener) => {
		if (typeof listener !== 'function') {
			return () => {};
		}
		listeners.add(listener);
		listener(getSnapshot());
		return () => listeners.delete(listener);
	};

	const waitForReady = () => {
		const snapshot = getSnapshot();
		if (snapshot.ready) {
			return Promise.resolve(snapshot);
		}
		start();
		return new Promise((resolve, reject) => {
			readyWaiters.add({ resolve, reject });
		});
	};

	return { emit, rejectReadyWaiters, subscribe, waitForReady };
};
