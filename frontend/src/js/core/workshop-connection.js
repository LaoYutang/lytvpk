import { getAPILineSnapshot, subscribeAPILineChange } from "./api-line.js";

// The Workshop proxy can change without changing the user's API line for
// player and map lookups. Drop Workshop views and cached URLs on either change.
const proxyListeners = new Set();
let activeProxy = "";
let proxyRevision = 0;
let imageBase = null;

export function setWorkshopProxyState(config) {
  const next = config.enabled ? JSON.stringify([config.type, config.host, config.port]) : "";
  if (next === activeProxy) return;
  activeProxy = next;
  proxyRevision++;
  for (const listener of proxyListeners) listener();
}

export function isWorkshopProxyEnabled() {
  return Boolean(activeProxy);
}

export function getWorkshopRoute() {
  const { line, generation } = getAPILineSnapshot();
  return { line: activeProxy ? "primary" : line, generation, proxyRevision };
}

export function isCurrentWorkshopRoute(route) {
  const current = getWorkshopRoute();
  return current.generation === route.generation && current.proxyRevision === route.proxyRevision;
}

export function subscribeWorkshopProxyChange(listener) {
  proxyListeners.add(listener);
  return () => proxyListeners.delete(listener);
}

export function subscribeWorkshopRouteChange(listener) {
  const offLine = subscribeAPILineChange(listener);
  const offProxy = subscribeWorkshopProxyChange(listener);
  return () => { offLine(); offProxy(); };
}

export function setWorkshopImageBaseURL(value) {
  imageBase = null;
  if (!URL.canParse(value)) return;
  const url = new URL(value);
  if (url.protocol === "http:" && url.hostname === "127.0.0.1" && url.port &&
      url.pathname === "/proxy" && url.searchParams.get("token") && url.href.endsWith("&url=")) {
    imageBase = url;
  }
}

function isLocalImage(url) {
  return url.hostname === "127.0.0.1" && ["/proxy", "/thumbnail"].includes(url.pathname);
}

// Session tokens and random loopback ports must never go to watch-later storage.
export function originalWorkshopImageURL(value) {
  if (!URL.canParse(value)) return "";
  const url = new URL(value);
  const source = isLocalImage(url) ? url.searchParams.get("url") : value;
  return /^https?:\/\//i.test(source) ? source : "";
}

export function workshopImageURL(value) {
  if (!isWorkshopProxyEnabled()) return value || "";
  if (!imageBase || !URL.canParse(value)) return "";
  const url = new URL(value);
  if (isLocalImage(url) && url.origin === imageBase.origin &&
      url.searchParams.get("token") === imageBase.searchParams.get("token")) return url.href;
  const source = originalWorkshopImageURL(value);
  if (!URL.canParse(source)) return "";
  const remote = new URL(source);
  if (remote.protocol !== "https:" || remote.username || remote.password ||
      !["images.steamusercontent.com", "cdn.steamusercontent.com"].includes(remote.host)) return "";
  return imageBase.href + encodeURIComponent(remote.href);
}
