(() => {
  const root = document.documentElement;

  const themeBtn = document.getElementById("theme-toggle");
  const syncThemeBtn = () => {
    if (!themeBtn) return;
    const dark = root.getAttribute("data-theme") !== "light";
    themeBtn.setAttribute("aria-pressed", dark ? "true" : "false");
    themeBtn.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
  };
  syncThemeBtn();
  if (themeBtn) {
    themeBtn.addEventListener("click", () => {
      const next = root.getAttribute("data-theme") === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      localStorage.setItem("ciroots-theme", next);
      syncThemeBtn();
    });
  }

  const nav = document.getElementById("site-nav");
  const navToggle = document.getElementById("nav-toggle");
  const setNavOpen = (open) => {
    if (!nav || !navToggle) return;
    nav.classList.toggle("is-open", open);
    navToggle.setAttribute("aria-expanded", open ? "true" : "false");
    navToggle.setAttribute("aria-label", open ? "Close menu" : "Open menu");
  };
  if (navToggle && nav) {
    navToggle.addEventListener("click", () => {
      setNavOpen(!nav.classList.contains("is-open"));
    });
    nav.querySelectorAll("a").forEach((a) => {
      a.addEventListener("click", () => setNavOpen(false));
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") setNavOpen(false);
    });
  }

  const lightbox = document.getElementById("demo-lightbox");
  const demoOpen = document.getElementById("demo-open");
  let lastFocus = null;
  const openLightbox = () => {
    if (!lightbox) return;
    lastFocus = document.activeElement;
    lightbox.hidden = false;
    document.body.classList.add("lightbox-open");
    const panel = lightbox.querySelector(".lightbox-panel");
    if (panel) panel.focus();
  };
  const closeLightbox = () => {
    if (!lightbox || lightbox.hidden) return;
    lightbox.hidden = true;
    document.body.classList.remove("lightbox-open");
    if (lastFocus && typeof lastFocus.focus === "function") lastFocus.focus();
  };
  if (demoOpen) demoOpen.addEventListener("click", openLightbox);
  if (lightbox) {
    lightbox.querySelectorAll("[data-lightbox-close]").forEach((el) => {
      el.addEventListener("click", closeLightbox);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") closeLightbox();
    });
  }

  const tabs = Array.from(document.querySelectorAll("[data-install-tab]"));
  const panels = Array.from(document.querySelectorAll("[data-install-panel]"));
  tabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      const id = tab.getAttribute("data-install-tab");
      tabs.forEach((t) => t.setAttribute("aria-selected", String(t === tab)));
      panels.forEach((p) => {
        p.hidden = p.getAttribute("data-install-panel") !== id;
      });
    });
  });

  document.querySelectorAll("[data-copy]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const target = document.querySelector(btn.getAttribute("data-copy"));
      if (!target) return;
      const text = target.innerText.trim();
      const live = btn.parentElement && btn.parentElement.querySelector("[data-live]");
      try {
        await navigator.clipboard.writeText(text);
        const prev = btn.textContent;
        btn.textContent = "Copied";
        if (live) live.textContent = "Copied to clipboard";
        setTimeout(() => {
          btn.textContent = prev;
          if (live) live.textContent = "";
        }, 1400);
      } catch {
        btn.textContent = "Select & copy";
        if (live) live.textContent = "Clipboard unavailable — select the code and copy manually";
      }
    });
  });

  const y = document.getElementById("year");
  if (y) y.textContent = String(new Date().getFullYear());
})();
