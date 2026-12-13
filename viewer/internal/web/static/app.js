// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
// Phylax Syslog Viewer - browser scripts

// Theme (A-1, A-5): the segmented control Light / Dark / Auto in the user
// menu. Light and Dark are stored in localStorage; Auto removes the key and
// follows the system (prefers-color-scheme), also when it changes while the
// page is open. The menu is rendered with Auto pressed; sync() marks the
// stored choice after every load and boosted navigation.
(() => {
	const root = document.documentElement;
	const key = "phylax-syslog-theme";
	const system = window.matchMedia("(prefers-color-scheme: dark)");
	const stored = () => {
		try {
			const value = localStorage.getItem(key);
			return value === "light" || value === "dark" ? value : "auto";
		} catch {
			return "auto";
		}
	};
	const apply = () => {
		const choice = stored();
		root.dataset.theme = choice === "auto" ? (system.matches ? "dark" : "light") : choice;
		for (const button of document.querySelectorAll("[data-theme-choice]")) {
			button.setAttribute("aria-pressed", String(button.dataset.themeChoice === choice));
		}
		for (const note of document.querySelectorAll("[data-theme-note]")) note.hidden = choice !== "auto";
	};

	apply();
	document.addEventListener("DOMContentLoaded", apply);
	document.addEventListener("htmx:afterSettle", apply);
	system.addEventListener("change", apply);
	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const button = target.closest("[data-theme-choice]");
		if (!button) return;
		try {
			if (button.dataset.themeChoice === "auto") localStorage.removeItem(key);
			else localStorage.setItem(key, button.dataset.themeChoice);
		} catch {
			// storage unavailable: the choice lasts for this page only
			root.dataset.theme = button.dataset.themeChoice === "auto" ? (system.matches ? "dark" : "light") : button.dataset.themeChoice;
			return;
		}
		apply();
	});
})();

// Menus (S-4): <details data-menu> opens without JavaScript; this closes it
// on Escape (focus back on its button) and on a click outside it.
(() => {
	const openMenus = () => document.querySelectorAll("details[data-menu][open]");
	document.addEventListener("keydown", (event) => {
		if (event.key !== "Escape") return;
		for (const menu of openMenus()) {
			menu.open = false;
			menu.querySelector("summary")?.focus();
		}
	});
	document.addEventListener("click", (event) => {
		const target = event.target;
		for (const menu of openMenus()) {
			if (!(target instanceof Node) || !menu.contains(target)) menu.open = false;
		}
	});
})();

// Live view: one EventSource per page. Rows arrive as rendered <tr> HTML;
// the newest is inserted at the top, the table keeps data-live-max rows.
// hx-boost swaps the page body, so the stream is closed before every swap
// and opened again when the new content contains a live panel.
//
// The stream is opened again without a page reload (R-2 to R-4) after a
// back/forward cache restore (pageshow), when the tab becomes visible and
// the stream was closed (an iPad waking up), and with the Reconnect button.
// It passes the newest id on the page as ?after=, so the server sends what
// arrived in between and no row appears twice. States (R-5): Connecting,
// Live, Paused, Reconnecting, Disconnected.
(() => {
	let current = null;

	function close() {
		if (current) {
			current.source?.close();
			current.listeners.abort();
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
		const pending = panel.querySelector("[data-live-pending]");
		const pauseButton = panel.querySelector("[data-live-pause]");
		const pauseLabel = pauseButton.querySelector("[data-live-pause-label]");
		const reconnectButton = panel.querySelector("[data-live-reconnect]");
		const maxRows = Number(panel.dataset.liveMax) || 100;
		// Rows already on the page (back/forward cache) give the id to resume from.
		let lastID = 0;
		for (const row of rows.rows) lastID = Math.max(lastID, Number(row.dataset.id) || 0);
		const state = {
			panel,
			source: null,
			listeners: new AbortController(),
			paused: false,
			pending: [],
			capped: false,
			opened: false,
		};
		current = state;
		const signal = state.listeners.signal;

		const render = () => {
			const ready = state.source ? state.source.readyState : EventSource.CLOSED;
			let text = "Disconnected";
			let kind = "fail";
			if (ready === EventSource.OPEN) {
				[text, kind] = state.paused ? ["Paused", "muted"] : ["Live", ""];
			} else if (ready === EventSource.CONNECTING) {
				[text, kind] = state.opened ? ["Reconnecting…", "degraded"] : ["Connecting…", "muted"];
			}
			statusText.textContent = text;
			indicator.className = "status-indicator " + kind;
			if (reconnectButton) reconnectButton.hidden = ready !== EventSource.CLOSED;
			// R-8: nothing to pause while the stream is closed.
			pauseButton.disabled = ready === EventSource.CLOSED;
		};
		// R-8: Pause while running, Resume (emphasised by app.css through
		// aria-pressed) while paused.
		const showPause = () => {
			pauseLabel.textContent = state.paused ? "Resume" : "Pause";
			pauseButton.setAttribute("aria-pressed", String(state.paused));
		};
		// R-8: the right-hand count is always the rows in the table; the count
		// of messages held back while paused stands next to the state.
		const updateCount = () => {
			const shown = rows.rows.length;
			empty.hidden = shown > 0 || state.pending.length > 0;
			count.textContent = shown === 1 ? "1 message" : shown + " messages";
			const held = state.paused && state.pending.length > 0;
			pending.hidden = !held;
			// R-7: the cap of data-live-max is reached ("100+").
			pending.textContent = held ? "· " + (state.capped ? maxRows + "+" : state.pending.length) + " new" : "";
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

		const connect = () => {
			state.source?.close();
			let url = panel.dataset.liveStream;
			if (lastID > 0) url += (url.includes("?") ? "&" : "?") + "after=" + lastID;
			const source = new EventSource(url);
			state.source = source;
			source.addEventListener("open", () => {
				state.opened = true;
				render();
			});
			// CONNECTING: the browser retries by itself; CLOSED: the server
			// refused the stream, only Reconnect, a wake-up or a reload help.
			source.addEventListener("error", render);
			source.addEventListener("message", (event) => {
				const id = Number(event.lastEventId);
				if (id > lastID) lastID = id;
				const row = parseRow(event.data);
				if (!row) return;
				if (state.paused) {
					if (state.pending.some((pending) => pending.dataset.id === row.dataset.id)) return;
					state.pending.push(row);
					if (state.pending.length > maxRows) {
						state.pending.shift();
						state.capped = true;
					}
				} else {
					insert(row);
				}
				updateCount();
			});
			render();
		};
		const reconnectIfClosed = () => {
			if (current === state && (!state.source || state.source.readyState === EventSource.CLOSED)) connect();
		};

		// Restored from the back/forward cache, the buttons show their old state.
		showPause();
		pauseButton.addEventListener("click", () => {
			state.paused = !state.paused;
			showPause();
			if (!state.paused) {
				state.pending.forEach(insert);
				state.pending = [];
				state.capped = false;
			}
			render();
			updateCount();
		}, { signal });
		reconnectButton?.addEventListener("click", () => {
			state.opened = false;
			connect();
		}, { signal });
		document.addEventListener("visibilitychange", () => {
			if (document.visibilityState === "visible") reconnectIfClosed();
		}, { signal });

		connect();
		updateCount();
	}

	document.addEventListener("DOMContentLoaded", open);
	document.addEventListener("htmx:beforeSwap", close);
	document.addEventListener("htmx:afterSettle", open);
	window.addEventListener("pagehide", close);
	// Back/forward cache: the page comes back with its rows but no stream.
	window.addEventListener("pageshow", (event) => {
		if (event.persisted) open();
	});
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

// Filter panel (messages, live): above 68.75rem (1100 px) always open. Below, collapsed
// by default; the last state is kept per page in localStorage. "Apply"
// collapses it, so the messages are visible at once. A failed query
// (data-filter-keep-open) keeps it open.
(() => {
	const narrow = window.matchMedia("(max-width: 68.75rem)");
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

// <details data-remember-open="<name>"> (overview: messages per day as a
// table) keeps its state in localStorage, across page loads and the periodic
// refresh that replaces it. Closed by default.
(() => {
	const prefix = "phylax-syslog-open-";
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
			// storage unavailable: closed next time
		}
	};
	const apply = (el) => {
		el.open = read(el.dataset.rememberOpen) === "open";
	};
	const applyIn = (root) => {
		if (root.matches("details[data-remember-open]")) apply(root);
		root.querySelectorAll("details[data-remember-open]").forEach(apply);
	};

	document.addEventListener("toggle", (event) => {
		const el = event.target;
		if (!(el instanceof HTMLDetailsElement) || !el.dataset.rememberOpen || !el.isConnected) return;
		write(el.dataset.rememberOpen, el.open ? "open" : "closed");
	}, true);
	document.addEventListener("htmx:load", (event) => {
		const root = event.detail && event.detail.elt;
		if (root instanceof Element) applyIn(root);
	});
	// The toggle event is dispatched asynchronously; leaving the page right
	// after a click (reload, link) can drop it. The open property is already
	// set at that point, so store the state once more when the page is hidden.
	window.addEventListener("pagehide", () => {
		document.querySelectorAll("details[data-remember-open]").forEach((el) => {
			write(el.dataset.rememberOpen, el.open ? "open" : "closed");
		});
	});
	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", () => applyIn(document.documentElement));
	} else {
		applyIn(document.documentElement);
	}
})();

// Phone header (S-6a): buttons with data-dialog open the navigation drawer or
// the account sheet as a modal <dialog>; [data-close] and a click on the
// backdrop close it, Escape closes it natively. An open user menu closes.
document.addEventListener("click", (event) => {
	const target = event.target;
	if (!(target instanceof Element)) return;
	const opener = target.closest("[data-dialog]");
	if (opener) {
		const dialog = document.getElementById(opener.dataset.dialog);
		if (dialog instanceof HTMLDialogElement && typeof dialog.showModal === "function") {
			event.preventDefault();
			for (const menu of document.querySelectorAll("details[data-menu][open]")) menu.open = false;
			dialog.showModal();
		}
		return;
	}
	if (target.closest("[data-close]")) {
		target.closest("dialog")?.close();
		return;
	}
	if (target instanceof HTMLDialogElement && target.open) target.close(); // the backdrop
});
// A boosted navigation from the drawer replaces the page; the modal must not
// outlive it (the inert page behind it would stay inert in some browsers).
document.addEventListener("htmx:beforeSwap", () => {
	for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
});

// Live view: the message cell is a button that shows the whole text inline
// (M-5). One delegated handler covers the rows the stream adds later; the
// state stays on the row while new rows arrive above it.
// Focusing the wide button by pointer would scroll the table sideways; the
// position at pointerdown is restored.
(() => {
	let kept = null;
	document.addEventListener("pointerdown", (event) => {
		const target = event.target;
		const toggle = target instanceof Element ? target.closest("[data-expand]") : null;
		const scroller = toggle?.closest(".table-scroll");
		kept = scroller ? { scroller, left: scroller.scrollLeft } : null;
	});
	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const toggle = target.closest("[data-expand]");
		if (!toggle) return;
		const expanded = toggle.getAttribute("aria-expanded") !== "true";
		toggle.setAttribute("aria-expanded", String(expanded));
		toggle.closest("tr")?.classList.toggle("expanded", expanded);
		if (kept) {
			kept.scroller.scrollLeft = kept.left;
			kept = null;
		}
	});
})();

// Message tables (list, live view, context of the detail page): a click
// anywhere in a row opens the detail page (data-href on the <tr>). Links,
// buttons and form fields keep their own action; selecting text in the row
// does not navigate. Ctrl/Cmd/Shift-click and the middle button open a new
// tab. One delegated handler also covers rows added later by htmx or SSE.
(() => {
	const ownAction = "a, button, input, select, textarea, label, summary, [contenteditable]";

	const rowOf = (event) => {
		const target = event.target;
		if (!(target instanceof Element) || target.closest(ownAction)) return null;
		const row = target.closest("tr[data-href]");
		if (!row) return null;
		const selection = window.getSelection();
		if (selection && selection.toString() !== "") return null;
		return row;
	};
	const openInNewTab = (row) => {
		window.open(new URL(row.dataset.href, location.href).href, "_blank", "noopener");
	};

	document.addEventListener("click", (event) => {
		if (event.button !== 0 || event.defaultPrevented) return;
		const row = rowOf(event);
		if (!row) return;
		if (event.ctrlKey || event.metaKey || event.shiftKey) {
			openInNewTab(row);
			return;
		}
		// Through the time link, so hx-boost and the saved list scroll position apply.
		const link = row.querySelector(".col-time a[href]");
		if (link) {
			link.click();
		} else {
			location.assign(row.dataset.href);
		}
	});
	document.addEventListener("auxclick", (event) => {
		if (event.button !== 1) return;
		const row = rowOf(event);
		if (!row) return;
		event.preventDefault();
		openInNewTab(row);
	});
})();

// Message detail: Raw | Formatted toggle, copy buttons and the keys ← / →
// for the older and newer message.
(() => {
	const panelOf = (el) => el.closest("[data-message-panel]");

	const showView = (panel, formatted) => {
		const raw = panel.querySelector("[data-message-raw]");
		const pretty = panel.querySelector("[data-message-formatted]");
		if (!raw || !pretty) return;
		raw.hidden = formatted;
		pretty.hidden = !formatted;
		panel.querySelectorAll("[data-message-view]").forEach((button) => {
			button.setAttribute("aria-pressed", String((button.dataset.messageView === "formatted") === formatted));
		});
	};

	const report = (panel, text) => {
		const status = panel.querySelector("[data-copy-status]");
		if (!status) return;
		status.textContent = text;
		clearTimeout(status.clearTimer);
		status.clearTimer = setTimeout(() => { status.textContent = ""; }, 3000);
	};

	// Without a secure context (plain HTTP) there is no Clipboard API; copying
	// a selected, off-screen text area still works in the browsers in use.
	const legacyCopy = (text) => {
		const area = document.createElement("textarea");
		area.value = text;
		area.setAttribute("readonly", "");
		area.className = "copy-buffer";
		document.body.append(area);
		area.select();
		let copied;
		try {
			copied = document.execCommand("copy");
		} catch {
			copied = false;
		}
		area.remove();
		return copied;
	};

	const selectContents = (el) => {
		const range = document.createRange();
		range.selectNodeContents(el);
		const selection = window.getSelection();
		selection.removeAllRanges();
		selection.addRange(range);
	};

	const copy = (button) => {
		const panel = panelOf(button);
		const raw = panel.querySelector("[data-message-raw]");
		const isLink = button.dataset.copy === "link";
		const text = isLink ? new URL(button.dataset.copyUrl, location.href).href : raw.textContent;
		const done = () => report(panel, isLink ? "Link copied" : "Text copied");
		const fallback = () => {
			if (legacyCopy(text)) {
				done();
			} else if (isLink) {
				window.prompt("Copy the link:", text);
			} else {
				// last resort: select the raw text for Ctrl+C / Cmd+C
				showView(panel, false);
				selectContents(raw);
				report(panel, "Text selected – press Ctrl+C to copy");
			}
		};
		if (window.isSecureContext && navigator.clipboard) {
			navigator.clipboard.writeText(text).then(done, fallback);
		} else {
			fallback();
		}
	};

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const viewButton = target.closest("[data-message-view]");
		if (viewButton) {
			showView(panelOf(viewButton), viewButton.dataset.messageView === "formatted");
			return;
		}
		const copyButton = target.closest("[data-copy]");
		if (copyButton && panelOf(copyButton)) copy(copyButton);
	});

	// ← / → must not take over keys that already do something: form fields,
	// text selection, browser shortcuts (Alt+← = back) and areas that scroll
	// horizontally (context table, long message lines, formatted JSON).
	const scrollsHorizontally = (el) => {
		for (let node = el; node instanceof Element && node !== document.body; node = node.parentElement) {
			if (node.scrollWidth > node.clientWidth) {
				const overflow = getComputedStyle(node).overflowX;
				if (overflow === "auto" || overflow === "scroll") return true;
			}
		}
		return false;
	};

	document.addEventListener("keydown", (event) => {
		if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
		if (event.shiftKey || event.altKey || event.ctrlKey || event.metaKey || event.isComposing || event.defaultPrevented) return;
		const target = event.target;
		if (target instanceof Element) {
			if (target.closest("input, textarea, select, [contenteditable]:not([contenteditable='false'])")) return;
			if (scrollsHorizontally(target)) return;
		}
		const selection = window.getSelection();
		if (selection && selection.toString() !== "") return;
		const link = document.querySelector(event.key === "ArrowLeft" ? 'a[data-step][rel~="prev"]' : 'a[data-step][rel~="next"]');
		if (!link) return;
		event.preventDefault();
		link.click();
	});
})();

// Hosts page: delete a host. One delegated handler for the buttons, so it
// works after boosted navigation and after the list is swapped; the dialog
// is rendered once by the server (form action with BASE_PATH, CSRF token)
// and only when deleting is possible (sign-in, service, SERVICE_API_TOKEN).
(() => {
	const dialogOf = () => document.getElementById("delete-host-dialog");
	const jobs = new Map();
	let refreshPending = false;

	const toast = (text) => {
		const el = document.createElement("div");
		el.className = "toast";
		el.setAttribute("role", "status");
		el.textContent = text;
		document.body.appendChild(el);
		setTimeout(() => el.remove(), 8000);
	};

	const plural = (count, word) => `${count.toLocaleString("en-US")} ${word}${count === 1 ? "" : "s"}`;

	const open = (button) => {
		const dialog = dialogOf();
		if (!dialog) return;
		const data = button.dataset;
		const form = dialog.querySelector("form");
		const device = data.device && data.device !== "-" ? data.device : "";
		const fields = { hostname: data.hostname, device, messageCount: data.messageCount, firstSeen: data.firstSeen, lastSeen: data.lastSeen };
		for (const [name, value] of Object.entries(fields)) {
			const field = dialog.querySelector(`[data-field="${name}"]`);
			if (field) field.textContent = value || "";
		}
		dialog.querySelector('[data-row="device"]').hidden = device === "";
		form.reset();
		form.elements.hostname.value = data.hostname || "";
		form.dataset.busy = "false";
		form.querySelector("fieldset").disabled = false;
		form.querySelector('button[type="submit"]').disabled = false;
		form.querySelector('button[type="submit"]').textContent = "Delete";
		dialog.querySelector(".dialog-progress").hidden = true;
		const error = dialog.querySelector(".dialog-error");
		error.hidden = true;
		error.textContent = "";
		dialog.showModal();
		if (jobs.has(data.hostname)) showProgress(data.hostname, jobs.get(data.hostname).result);
		// Focus on Cancel: an Enter right after opening must not delete.
		dialog.querySelector("[data-dialog-close]").focus();
	};

	// Reloads the content of the hosts page without a full page load.
	const refresh = () => {
		if (dialogOf()?.open) {
			refreshPending = true;
			return;
		}
		refreshPending = false;
		const url = window.location.pathname + window.location.search;
		if (window.htmx && document.querySelector(".page-body")) {
			window.htmx.ajax("GET", url, { target: ".page-body", select: ".page-body", swap: "outerHTML" });
		} else {
			window.location.reload();
		}
	};

	const readResponse = async (response) => {
		let result = {};
		try {
			result = await response.json();
		} catch {
			throw new Error(`The viewer answered ${response.status} without a valid deletion status.`);
		}
		if (!response.ok) throw new Error(result.error || `The viewer answered ${response.status}.`);
		if (!["running", "done", "failed"].includes(result.state)) throw new Error("The service returned an invalid deletion state.");
		return result;
	};

	// The marker of a running deletion is a second line in the host cell: the
	// actions column is only as wide as the delete button. The host cell sorts
	// by its data-sort value, so the marker does not change the order.
	const showProgress = (host, result) => {
		for (const button of document.querySelectorAll(".delete-host-btn")) {
			if (button.dataset.hostname !== host) continue;
			const cell = button.closest("tr")?.querySelector(".col-host");
			if (!cell) continue;
			let marker = cell.querySelector("[data-deletion-state]");
			if (result.state !== "running") {
				marker?.remove();
				continue;
			}
			if (!marker) {
				marker = document.createElement("span");
				marker.dataset.deletionState = "";
				marker.className = "cell-sub";
				cell.append(marker);
			}
			marker.textContent = `deleting… ${plural(result.deletedMessages || 0, "message")}`;
		}
		const dialog = dialogOf();
		const form = dialog?.querySelector("form");
		if (!form || form.elements.hostname.value !== host) return;
		const running = result.state === "running";
		form.dataset.busy = String(running);
		form.querySelector("fieldset").disabled = running;
		const button = form.querySelector('button[type="submit"]');
		button.disabled = running;
		button.textContent = running ? "Deleting…" : "Delete";
		const progress = dialog.querySelector(".dialog-progress");
		progress.hidden = false;
		progress.textContent = `${running ? "Deleting…" : "Deleted"} ${plural(result.deletedMessages || 0, "message")}`;
		const error = dialog.querySelector(".dialog-error");
		error.hidden = !result.error;
		error.textContent = result.error || "";
	};

	const monitor = async (host, statusURL, initial) => {
		if (jobs.has(host)) return;
		const job = { result: initial };
		jobs.set(host, job);
		let reportedError = false;
		while (job.result.state === "running") {
			showProgress(host, job.result);
			await new Promise((resolve) => setTimeout(resolve, 1500));
			try {
				const response = await fetch(`${statusURL}?hostname=${encodeURIComponent(host)}`, {
					credentials: "same-origin", headers: { Accept: "application/json" },
				});
				if (response.status === 204) {
					job.result = { ...job.result, state: "failed", error: "The service no longer has this deletion's status (it may have restarted). Counts reflect the last reported progress." };
					break;
				}
				job.result = await readResponse(response);
				reportedError = false;
			} catch (err) {
				const text = `Deletion status for ${host} is unavailable; retrying. ${err.message}`;
				if (!reportedError) toast(text);
				reportedError = true;
				showProgress(host, { ...job.result, error: text });
			}
		}
		const result = job.result;
		jobs.delete(host);
		showProgress(host, result);
		const parts = [plural(result.deletedMessages || 0, "message"), plural(result.deletedFiles || 0, "file")];
		if (result.variant === "removeHost") parts.push(plural(result.deletedHistoryRows || 0, "history row"));
		if (result.state === "failed") {
			toast(`Deletion of ${host} failed after deleting ${parts.join(", ")}: ${result.error}`);
		} else {
			const dialog = dialogOf();
			if (dialog?.querySelector("form").elements.hostname.value === host) dialog.close();
			const kept = result.hostEntryKept ? ` ${host} sent new messages meanwhile and stays in the list.` : "";
			toast(`${result.variant === "removeHost" ? "Removed" : "Deleted the messages of"} ${host}: ${parts.join(", ")}.${kept}`);
		}
		refresh();
	};

	// Discover jobs after navigation/reload as well as jobs started in this tab.
	const discover = async (event) => {
		if (event?.type === "htmx:afterSettle" && event.target instanceof Element && !event.target.contains(dialogOf())) return;
		const form = dialogOf()?.querySelector("form");
		const statusURL = form?.dataset.statusUrl;
		const discoveryURL = form?.dataset.discoveryUrl;
		if (!statusURL || !discoveryURL) return;
		const buttons = Array.from(document.querySelectorAll(".delete-host-btn"));
		for (const button of buttons) {
			const host = button.dataset.hostname;
			if (jobs.has(host)) {
				showProgress(host, jobs.get(host).result);
			}
		}
		try {
			const response = await fetch(`${discoveryURL}?state=running`, {
				credentials: "same-origin", headers: { Accept: "application/json" },
			});
			const result = await response.json();
			if (!response.ok) {
				toast(`Host deletion status could not be loaded: ${result?.error || `The viewer answered ${response.status}.`}`);
				return;
			}
			if (!result || typeof result !== "object" || Array.isArray(result)) {
				toast("Host deletion status could not be loaded: The service returned invalid deletion statuses.");
				return;
			}
			for (const button of buttons) {
				const host = button.dataset.hostname;
				if (Object.hasOwn(result, host) && result[host]?.state === "running") {
					void monitor(host, statusURL, result[host]);
				}
			}
		} catch (err) {
			toast(`Host deletion status could not be loaded: ${err.message}`);
		}
	};

	const submit = async (dialog, form) => {
		const button = form.querySelector('button[type="submit"]');
		const error = dialog.querySelector(".dialog-error");
		const label = button.textContent;
		const host = form.elements.hostname.value;
		const statusURL = form.dataset.statusUrl;
		const body = new URLSearchParams(new FormData(form));
		form.dataset.busy = "true";
		button.disabled = true;
		button.textContent = "Deleting…";
		error.hidden = true;
		try {
			const response = await fetch(form.action, {
				method: "POST",
				body,
				credentials: "same-origin",
				headers: { Accept: "application/json" },
			});
			if (response.status === 409) {
				// Started elsewhere (another tab or person): follow that job.
				void monitor(host, statusURL, { state: "running", variant: body.get("variant"), deletedMessages: 0 });
				return;
			}
			const result = await readResponse(response);
			void monitor(host, statusURL, result);
		} catch (err) {
			if (form.elements.hostname.value === host) {
				error.textContent = err instanceof Error && err.message ? err.message : "The deletion failed.";
				error.hidden = false;
			}
		} finally {
			if (form.elements.hostname.value === host && !jobs.has(host)) {
				form.dataset.busy = "false";
				button.textContent = label;
				button.disabled = false;
			}
		}
	};

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const button = target.closest(".delete-host-btn");
		if (button) {
			event.preventDefault();
			open(button);
			return;
		}
		const close = target.closest("#delete-host-dialog [data-dialog-close]");
		if (close) {
			const dialog = dialogOf();
			if (dialog) dialog.close();
		}
	});

	document.addEventListener("submit", (event) => {
		const form = event.target;
		if (!(form instanceof HTMLFormElement) || form.id !== "delete-host-form") return;
		event.preventDefault();
		const dialog = form.closest("dialog");
		if (form.dataset.busy === "true") return;
		submit(dialog, form);
	});

	document.addEventListener("close", (event) => {
		if (event.target.id === "delete-host-dialog" && refreshPending) refresh();
	}, true);
	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", discover, { once: true });
	} else {
		void discover();
	}
	document.addEventListener("htmx:afterSettle", discover);
	document.addEventListener("htmx:historyRestore", discover);
})();

// Hosts page: sortable columns. A click on a header button sorts the rows in
// the browser (the page has no paging, every host is in the table). Cells
// sort by their data-sort value (Unix ms, plain counts, numeric severity),
// else by their text; empty values ("", "-", "–") stay last in both
// directions, ties are ordered by hostname. The first click sorts in the
// header's data-sort-first direction (default ascending), the next one
// reverses it. The order lasts until the page is loaded again. Delegated, so
// it works after boosted navigation and after the list is swapped.
(() => {
	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

	const valueOf = (row, index) => {
		const cell = row.cells[index];
		if (!cell) return "";
		const value = (cell.dataset.sort ?? cell.textContent).trim();
		return value === "-" || value === "–" ? "" : value;
	};

	// A table with data-sort-groups has one tbody per item (hosts page: the
	// host row and the rows of its tags); the tbodies are sorted by their
	// first row, so a host keeps its tag rows.
	const sortBy = (header, direction) => {
		const table = header.closest("table");
		const groups = table.hasAttribute("data-sort-groups");
		const body = table.tBodies[0];
		if (!body) return;
		const index = header.cellIndex;
		const numeric = header.dataset.sortType === "number";
		const sign = direction === "descending" ? -1 : 1;
		const items = groups ? Array.from(table.tBodies) : Array.from(body.rows);
		const rowOf = (item) => (groups ? item.rows[0] : item);
		items.sort((a, b) => {
			const va = valueOf(rowOf(a), index);
			const vb = valueOf(rowOf(b), index);
			if (va === "" || vb === "") {
				if (va !== vb) return va === "" ? 1 : -1;
			} else {
				const order = numeric ? Number(va) - Number(vb) : collator.compare(va, vb);
				if (order !== 0) return sign * order;
			}
			return collator.compare(valueOf(rowOf(a), 0), valueOf(rowOf(b), 0));
		});
		(groups ? table : body).append(...items);
		for (const cell of header.parentElement.cells) {
			if (cell !== header) cell.removeAttribute("aria-sort");
		}
		header.setAttribute("aria-sort", direction);
	};

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const button = target.closest("table[data-sortable] th > .sort-btn");
		if (!button) return;
		const header = button.parentElement;
		const current = header.getAttribute("aria-sort");
		const first = header.dataset.sortFirst === "descending" ? "descending" : "ascending";
		const next = current === "ascending" ? "descending" : current === "descending" ? "ascending" : first;
		sortBy(header, next);
	});
})();

// Hosts page: tags per host (#183). The button in the host cell shows or
// hides the tag rows of its tbody; more than ten tags end with "+n more",
// which reveals the rest. Expanded hosts are kept in localStorage (if
// available) and applied again after the list is swapped (refresh after a
// deletion, boosted navigation, history restore); "+n more" lasts for the
// page view. Delegated, so it works after every swap.
(() => {
	const key = "phylax-syslog-hosts-expanded";
	const showAll = new Set();
	const readExpanded = () => {
		try {
			const value = JSON.parse(localStorage.getItem(key) || "[]");
			return new Set(Array.isArray(value) ? value : []);
		} catch {
			return new Set();
		}
	};
	let expanded = readExpanded();
	const save = () => {
		try {
			if (expanded.size === 0) localStorage.removeItem(key);
			else localStorage.setItem(key, JSON.stringify([...expanded]));
		} catch {
			// storage unavailable: the state lasts for the page view
		}
	};

	const render = (button) => {
		const group = button.closest("tbody");
		if (!group) return;
		const host = button.dataset.tagToggle;
		const open = expanded.has(host);
		const all = showAll.has(host);
		button.setAttribute("aria-expanded", String(open));
		for (const row of group.querySelectorAll("tr[data-tag-row]")) {
			if (row.hasAttribute("data-tag-more-row")) row.hidden = !open || all;
			else row.hidden = !open || (row.hasAttribute("data-tag-extra") && !all);
		}
	};
	const renderIn = (root) => {
		root.querySelectorAll("button[data-tag-toggle]").forEach(render);
	};

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const toggle = target.closest("button[data-tag-toggle]");
		if (toggle) {
			const host = toggle.dataset.tagToggle;
			if (expanded.has(host)) expanded.delete(host);
			else expanded.add(host);
			save();
			render(toggle);
			return;
		}
		const more = target.closest("button[data-tag-more]");
		if (!more) return;
		const group = more.closest("tbody");
		const button = group?.querySelector("button[data-tag-toggle]");
		if (!button) return;
		showAll.add(button.dataset.tagToggle);
		render(button);
		// The button disappears: focus moves to the first revealed tag.
		group.querySelector("tr[data-tag-extra] a")?.focus();
	});
	// Another tab may have changed the stored state.
	window.addEventListener("storage", (event) => {
		if (event.key !== key) return;
		expanded = readExpanded();
		renderIn(document);
	});
	document.addEventListener("htmx:load", (event) => {
		const root = event.detail && event.detail.elt;
		if (root instanceof Element) renderIn(root);
	});
	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", () => renderIn(document));
	} else {
		renderIn(document);
	}
})();
