// Each level owns one sliding background. Layout changes and the first
// measurement after a hidden panel opens should place it without a slide.
export function positionDownloadIndicator(nav, selected, skipTransition = false) {
  const indicator = nav?.querySelector(".settings-active-indicator");
  if (!indicator || !selected || nav.hidden) return;
  const navRect = nav.getBoundingClientRect();
  if (!navRect.width) return;
  const rect = selected.getBoundingClientRect();
  const horizontal = window.matchMedia("(max-width: 640px)").matches;
  if (nav.getAttribute("role") === "tablist") {
    nav.setAttribute("aria-orientation", horizontal ? "horizontal" : "vertical");
  }
  const instant = skipTransition || window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (instant) indicator.style.transition = "none";
  indicator.style.width = horizontal ? `${rect.width}px` : "";
  indicator.style.height = `${rect.height}px`;
  const y = rect.top - navRect.top + nav.scrollTop;
  indicator.style.transform = horizontal
    ? `translate(${rect.left - navRect.left + nav.scrollLeft}px, ${y}px)`
    : `translateY(${y}px)`;
  if (instant) {
    void indicator.offsetHeight;
    indicator.style.transition = "";
  }
}
