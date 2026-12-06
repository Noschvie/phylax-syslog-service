// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Phylax Syslog Viewer - theme before the first paint (A-2). Loaded as a
// blocking script in <head>, so the page never flashes light in dark mode.
// The stored choice (Light/Dark) wins; without one the system setting
// applies (Auto). app.js keeps it up to date and drives the theme control.
(() => {
	let choice = null;
	try {
		choice = localStorage.getItem("phylax-syslog-theme");
	} catch {
		// storage unavailable: follow the system
	}
	if (choice !== "light" && choice !== "dark") {
		choice = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
	}
	document.documentElement.dataset.theme = choice;
	// Scripts run: the phone header with its drawer replaces the page row (S-6a).
	document.documentElement.classList.add("js");
})();
