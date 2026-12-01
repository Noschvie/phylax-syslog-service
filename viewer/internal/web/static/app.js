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
