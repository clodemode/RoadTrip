// Runs the page's own static/js/plan.js against a small stand-in for Leaflet
// and the Plan page, taps one thing on the map, and prints what the map did.
// Reads on stdin: {plan, tapPin}. plan is window.PLAN as the page carries it;
// tapPin is a day number: the night's-end pin of that day is tapped once.
// Prints {pins, fits, focusPts, popup, allHidden}: the day pins drawn, how many
// times the map was fitted after the first draw, the points of the last fit as
// [lat,lng], whether the tapped pin still has its popup, and whether the
// "whole trip" button is hidden. It is not a browser: nothing is painted.
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const i = JSON.parse(readFileSync(0, 'utf8'));
const fits = [];
const pins = [];               // {day, layer}

const layer = (kind, opts) => {
  const l = { kind, opts: opts || {}, handlers: {}, popup: null,
    addTo() { return l; }, bindPopup(h) { l.popup = h; return l; }, bindTooltip() { return l; },
    unbindTooltip() { return l; }, setStyle() { return l; }, bringToFront() { return l; },
    on(ev, f) { (l.handlers[ev] = l.handlers[ev] || []).push(f); return l; } };
  return l;
};
const map = { invalidateSize() {}, fitBounds(b) { fits.push(b.pts); return map; }, on() { return map; } };
const L = {
  layerGroup: () => { const g = { addTo() { return g; }, clearLayers() { pins.length = 0; return g; } }; return g; },
  polyline: (pts) => Object.assign(layer('line'), { pts }),
  circleMarker: () => layer('dot'),
  divIcon: (o) => o,
  marker: (ll, opts) => {
    const m = layer('marker', opts);
    const g = /class="day-pin-b"[^>]*>d(\d+)</.exec((opts.icon && opts.icon.html) || '');
    if (g) pins.push({ day: +g[1], layer: m });
    return m;
  },
  latLngBounds: (pts) => ({ pts }),
};
const el = () => ({ hidden: false, addEventListener() {}, getBoundingClientRect: () => ({ top: 0 }) });
const allBtn = el();
const document = {
  documentElement: { classList: { add() {} } },
  getElementById: (id) => (id === 'map' ? el() : id === 'plan-all' ? allBtn : null),
  querySelectorAll: () => [],
};
const window = { PLAN: i.plan, addEventListener() {} };
const RTMap = { create: () => map, controls() {} };
const ctx = { window, document, L, RTMap, location: { pathname: '/plan' }, console };
vm.runInNewContext(readFileSync(new URL('../static/js/plan.js', import.meta.url), 'utf8'), ctx);

const drawn = pins.map((p) => p.day);
const before = fits.length;
const pin = pins.find((p) => p.day === i.tapPin);
if (pin) (pin.layer.handlers.click || []).forEach((f) => f({}));
process.stdout.write(JSON.stringify({
  pins: drawn, fits: fits.length - before, focusPts: fits.length > before ? fits[fits.length - 1] : [],
  popup: !!(pin && pin.layer.popup), allHidden: allBtn.hidden,
}));
