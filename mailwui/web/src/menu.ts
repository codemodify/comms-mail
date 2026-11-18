// The window's menus, in the page: the app menu (F10, the Menu button),
// the message menu and the folder menu (a right click, Shift+F10, the
// ContextMenu key). One popup at a time; a submenu opens beside its row.
// The arrows move, Enter or Space runs, Right opens a submenu, Left or
// Escape closes it; a click elsewhere closes them all.

export interface MenuItem {
	label?: string;
	key?: string; // the key shown, the window's own
	run?: () => void;
	sub?: () => MenuItem[];
	checked?: boolean; // a check or radio item
	disabled?: boolean;
	sep?: boolean;
	id?: string;
}

let open: HTMLUListElement[] = [];
let returnFocus: HTMLElement | null = null;

export function menuOpen(): boolean {
	return open.length > 0;
}

export function closeMenus(focusBack = true): void {
	for (const m of open.slice(1)) m.remove();
	open = [];
	const root = document.getElementById("menu");
	if (root) root.hidden = true;
	if (focusBack && returnFocus) returnFocus.focus();
	returnFocus = null;
}

function build(items: MenuItem[], level: number): HTMLUListElement {
	const ul = level === 0 ? (document.getElementById("menu") as HTMLUListElement) : document.createElement("ul");
	ul.className = "menu";
	ul.setAttribute("role", "menu");
	ul.replaceChildren();
	for (const item of items) {
		const li = document.createElement("li");
		if (item.sep) {
			li.setAttribute("role", "separator");
			ul.append(li);
			continue;
		}
		li.setAttribute("role", item.checked === undefined ? "menuitem" : "menuitemcheckbox");
		if (item.checked !== undefined) li.setAttribute("aria-checked", String(item.checked));
		if (item.disabled) li.setAttribute("aria-disabled", "true");
		if (item.sub) li.setAttribute("aria-haspopup", "menu");
		if (item.id) li.id = item.id;
		li.tabIndex = -1;
		const tick = document.createElement("span");
		tick.className = "tick";
		tick.textContent = item.checked ? "✓" : "";
		const label = document.createElement("span");
		label.className = "label";
		label.textContent = item.label ?? "";
		const key = document.createElement("span");
		key.className = "key";
		key.textContent = item.sub ? "›" : item.key ?? "";
		li.append(tick, label, key);
		const act = () => {
			if (item.disabled) return;
			if (item.sub) {
				openSub(li, item.sub(), level + 1);
				return;
			}
			closeMenus();
			item.run?.();
		};
		li.addEventListener("click", (e) => {
			e.stopPropagation();
			act();
		});
		li.addEventListener("mouseenter", () => {
			li.focus();
			while (open.length > level + 1) open.pop()?.remove();
			if (item.sub && !item.disabled) openSub(li, item.sub(), level + 1);
		});
		li.addEventListener("keydown", (e) => {
			const rows = [...ul.querySelectorAll<HTMLElement>(":scope > li[role^=menuitem]")];
			const at = rows.indexOf(li);
			switch (e.key) {
				case "ArrowDown":
					rows[(at + 1) % rows.length]?.focus();
					break;
				case "ArrowUp":
					rows[(at - 1 + rows.length) % rows.length]?.focus();
					break;
				case "Home":
					rows[0]?.focus();
					break;
				case "End":
					rows[rows.length - 1]?.focus();
					break;
				case "Enter":
				case " ":
					act();
					break;
				case "ArrowRight":
					if (item.sub && !item.disabled) act();
					break;
				case "ArrowLeft":
				case "Escape":
					if (level > 0) {
						open.pop()?.remove();
						const owner = open[level - 1]?.querySelector<HTMLElement>(`li[aria-expanded=true]`);
						owner?.removeAttribute("aria-expanded");
						owner?.focus();
					} else {
						closeMenus();
					}
					break;
				case "F10":
					closeMenus();
					break;
				default:
					return;
			}
			e.preventDefault();
			e.stopPropagation();
		});
		ul.append(li);
	}
	return ul;
}

function place(ul: HTMLElement, x: number, y: number): void {
	ul.style.left = "0px";
	ul.style.top = "0px";
	const r = ul.getBoundingClientRect();
	ul.style.left = Math.max(4, Math.min(x, window.innerWidth - r.width - 4)) + "px";
	ul.style.top = Math.max(4, Math.min(y, window.innerHeight - r.height - 4)) + "px";
}

function openSub(row: HTMLElement, items: MenuItem[], level: number): void {
	while (open.length > level) open.pop()?.remove();
	for (const sib of row.parentElement?.querySelectorAll("li[aria-expanded]") ?? []) sib.removeAttribute("aria-expanded");
	row.setAttribute("aria-expanded", "true");
	const ul = build(items, level);
	document.body.append(ul);
	open.push(ul);
	const r = row.getBoundingClientRect();
	place(ul, r.right - 2, r.top - 4);
	(ul.querySelector<HTMLElement>("li[role^=menuitem]:not([aria-disabled=true])") ?? ul.querySelector<HTMLElement>("li[role^=menuitem]"))?.focus();
}

// showMenu opens items at (x, y), its first row focused; focus goes back
// to where it was when the menu closes.
export function showMenu(items: MenuItem[], x: number, y: number): void {
	closeMenus(false);
	returnFocus = document.activeElement as HTMLElement | null;
	const ul = build(items, 0);
	ul.hidden = false;
	open.push(ul);
	place(ul, x, y);
	ul.querySelector<HTMLElement>("li[role^=menuitem]")?.focus();
}

// showMenuUnder opens items under element.
export function showMenuUnder(items: MenuItem[], element: HTMLElement): void {
	const r = element.getBoundingClientRect();
	showMenu(items, r.left, r.bottom + 2);
}

document.addEventListener("mousedown", (e) => {
	if (!open.length) return;
	if (open.some((m) => m.contains(e.target as Node))) return;
	closeMenus(false);
});
