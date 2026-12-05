// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
// Phylax Syslog Viewer - theme toggle, as in the PMSS API Tester

(() => {
	const root = document.documentElement;
	const savedTheme = localStorage.getItem("phylax-syslog-theme");
	if (savedTheme === "light" || savedTheme === "dark") {
		root.dataset.theme = savedTheme;
	}

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const toggle = target.closest(".theme-toggle");
		if (!toggle) return;
		const theme = root.dataset.theme === "dark" ? "light" : "dark";
		root.dataset.theme = theme;
		localStorage.setItem("phylax-syslog-theme", theme);
	});
})();

// Live view: one EventSource per page. Rows arrive as rendered <tr> HTML;
// the newest is inserted at the top, the table keeps data-live-max rows.
// hx-boost swaps the page body, so the stream is closed before every swap
// and opened again when the new content contains a live panel.
(() => {
	let current = null;

	function close() {
		if (current) {
			current.source.close();
			current = null;
		}
	}

	function parseRow(html) {
		const template = document.createElement("template");
		template.innerHTML = html.trim();
		const row = template.content.firstElementChild;
		return row instanceof HTMLTableRowElement ? row : null;
	}

	function open() {
		const panel = document.querySelector("[data-live-stream]");
		if (!panel) {
			close();
			return;
		}
		if (current && current.panel === panel) return;
		close();

		const rows = panel.querySelector("[data-live-rows]");
		const scroller = panel.querySelector(".table-scroll");
		const empty = panel.querySelector("[data-live-empty]");
		const status = panel.querySelector("[data-live-status]");
		const statusText = panel.querySelector("[data-live-status-text]");
		const indicator = status.querySelector(".status-indicator");
		const count = panel.querySelector("[data-live-count]");
		const pauseButton = panel.querySelector("[data-live-pause]");
		const maxRows = Number(panel.dataset.liveMax) || 100;
		const state = { panel, source: new EventSource(panel.dataset.liveStream), paused: false, pending: [] };
		current = state;

		const setStatus = (text, kind) => {
			statusText.textContent = text;
			indicator.className = "status-indicator " + kind;
		};
		const updateCount = () => {
			const shown = rows.rows.length;
			empty.hidden = shown > 0 || state.pending.length > 0;
			count.textContent = state.paused && state.pending.length > 0
				? state.pending.length + " new while paused"
				: shown === 1 ? "1 message" : shown + " messages";
		};
		// The newest row is at the top. While the user has scrolled down in
		// the table, new rows must not push the rows they read out of view:
		// the scroll position grows by the height of the inserted row. At the
		// top, the view follows the newest row. Browser scroll anchoring is
		// off for the table (app.css), so this works the same in Safari.
		const insert = (row) => {
			if (rows.querySelector('tr[data-id="' + row.dataset.id + '"]')) return;
			const away = scroller && scroller.scrollTop > 4;
			row.classList.add("live-new");
			rows.prepend(row);
			if (away) scroller.scrollTop += row.getBoundingClientRect().height;
			while (rows.rows.length > maxRows) rows.lastElementChild.remove();
		};

		state.source.addEventListener("open", () => setStatus("Live", ""));
		state.source.addEventListener("error", () => {
			setStatus(state.source.readyState === EventSource.CLOSED ? "Disconnected – reload the page" : "Reconnecting…", "degraded");
		});
		state.source.addEventListener("message", (event) => {
			const row = parseRow(event.data);
			if (!row) return;
			if (state.paused) {
				state.pending.push(row);
				if (state.pending.length > maxRows) state.pending.shift();
			} else {
				insert(row);
			}
			updateCount();
		});
		pauseButton.addEventListener("click", () => {
			state.paused = !state.paused;
			pauseButton.textContent = state.paused ? "Resume" : "Pause";
			pauseButton.setAttribute("aria-pressed", String(state.paused));
			if (!state.paused) {
				state.pending.forEach(insert);
				state.pending = [];
			}
			if (state.source.readyState === EventSource.OPEN) {
				setStatus(state.paused ? "Paused" : "Live", state.paused ? "muted" : "");
			}
			updateCount();
		});
		updateCount();
	}

	document.addEventListener("DOMContentLoaded", open);
	document.addEventListener("htmx:beforeSwap", close);
	document.addEventListener("htmx:afterSettle", open);
	window.addEventListener("pagehide", close);
})();

// List pages: the table scrolls inside its panel. Opening a row (detail page)
// and going back keeps the scroll position of the table. The position is kept
// for this tab only and used once.
(() => {
	const key = "phylax-syslog-list-scroll";

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const box = target.closest(".fit-viewport .table-scroll");
		if (!box || !target.closest("a[href]")) return;
		try {
			sessionStorage.setItem(key, JSON.stringify({ url: location.href, top: box.scrollTop }));
		} catch {
			// storage unavailable: the list opens at the top
		}
	}, true);

	const restore = () => {
		let saved = null;
		try {
			saved = JSON.parse(sessionStorage.getItem(key) || "null");
		} catch {
			return;
		}
		if (!saved || saved.url !== location.href) return;
		const box = document.querySelector(".fit-viewport .table-scroll");
		if (!box) return;
		box.scrollTop = saved.top;
		try {
			sessionStorage.removeItem(key);
		} catch {
			// nothing to clean up
		}
	};

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", restore);
	} else {
		restore();
	}
	document.addEventListener("htmx:afterSettle", restore);
	document.addEventListener("htmx:historyRestore", restore);
	window.addEventListener("pageshow", restore);
})();

// Periodic refresh of page parts (overview, service page, status bar): an
// element with data-refresh="<seconds>" gets the htmx event "refresh" when
// that time has passed, but only while the tab is visible. Returning to a
// hidden tab refreshes at once if the time has passed. The swapped element
// starts a new period. (htmx trigger filters would need eval, which the CSP
// forbids.)
(() => {
	const last = new WeakMap();

	const tick = () => {
		if (document.visibilityState !== "visible" || !window.htmx) return;
		const now = Date.now();
		for (const el of document.querySelectorAll("[data-refresh]")) {
			const seconds = Number(el.dataset.refresh);
			if (!(seconds > 0)) continue;
			if (!last.has(el)) last.set(el, now);
			if (now - last.get(el) >= seconds * 1000) {
				last.set(el, now);
				window.htmx.trigger(el, "refresh");
			}
		}
	};

	// The period starts when the element arrives (page load or swap).
	document.addEventListener("htmx:load", (event) => {
		const root = event.detail && event.detail.elt;
		if (!(root instanceof Element)) return;
		const now = Date.now();
		if (root.matches("[data-refresh]")) last.set(root, now);
		for (const el of root.querySelectorAll("[data-refresh]")) last.set(el, now);
	});

	setInterval(tick, 5000);
	document.addEventListener("visibilitychange", tick);
})();

// Filter panel (messages, live): above 1100 px always open. Below, collapsed
// by default; the last state is kept per page in localStorage. "Apply"
// collapses it, so the messages are visible at once. A failed query
// (data-filter-keep-open) keeps it open.
(() => {
	const narrow = window.matchMedia("(max-width: 1100px)");
	const prefix = "phylax-syslog-filter-";
	// State set by this script; toggle events with this state are not the user's.
	const expected = new WeakMap();

	const read = (name) => {
		try {
			return localStorage.getItem(prefix + name);
		} catch {
			return null;
		}
	};
	const write = (name, state) => {
		try {
			localStorage.setItem(prefix + name, state);
		} catch {
			// storage unavailable: the default applies next time
		}
	};

	const apply = (panel) => {
		const open = !narrow.matches || panel.hasAttribute("data-filter-keep-open") || read(panel.dataset.filterPanel) === "open";
		expected.set(panel, open);
		panel.open = open;
	};
	const applyAll = () => document.querySelectorAll("[data-filter-panel]").forEach(apply);

	document.addEventListener("toggle", (event) => {
		const panel = event.target;
		if (!(panel instanceof HTMLDetailsElement) || !panel.dataset.filterPanel) return;
		if (!panel.isConnected || expected.get(panel) === panel.open) return;
		// A panel inserted with "open" fires toggle by itself; it is new, not the user's.
		if (!narrow.matches || !expected.has(panel)) {
			apply(panel);
			return;
		}
		expected.set(panel, panel.open);
		write(panel.dataset.filterPanel, panel.open ? "open" : "closed");
	}, true);

	document.addEventListener("submit", (event) => {
		const form = event.target;
		if (!(form instanceof HTMLFormElement)) return;
		const panel = form.closest("[data-filter-panel]");
		if (panel && narrow.matches) write(panel.dataset.filterPanel, "closed");
	}, true);

	document.addEventListener("htmx:load", (event) => {
		const root = event.detail && event.detail.elt;
		if (!(root instanceof Element)) return;
		if (root.matches("[data-filter-panel]")) apply(root);
		root.querySelectorAll("[data-filter-panel]").forEach(apply);
	});
	document.addEventListener("htmx:historyRestore", applyAll);
	narrow.addEventListener("change", applyAll);
	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", applyAll);
	} else {
		applyAll();
	}
})();
