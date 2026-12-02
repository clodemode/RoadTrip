/* roadtrip — post form: where the pin comes from, said out loud before you post.
 *
 * Three sources, one privacy toggle:
 *   Photo GPS   — parsed HERE, out of the first 256 KB of the chosen file, so
 *                 the number is on screen before the upload starts. No library
 *                 and no CDN: the site ships one static binary and loads
 *                 nothing from a network it does not serve itself.
 *   My phone    — navigator.geolocation, asked once on load (https; Safari
 *                 prompts once per site). Safari strips EXIF GPS from a web
 *                 camera capture, so on the road this is usually the winner.
 *   Checkpoint  — whatever is picked in the Checkpoint select.
 *
 * "Fuzz location" publishes a 0.01° cell instead of the point. It ticks itself
 * at a private place (window.RT_PRIVATE — the fuzzed checkpoints) and is clear
 * everywhere else, so leaving the form alone protects the home and stays exact
 * on the road. The server decides all of this again for itself; everything
 * here is a display line and a stated preference.
 */
(function () {
  'use strict';

  // --- EXIF: JPEG APP1 -> TIFF -> IFD0 -> GPS IFD ---------------------------
  // Hand-rolled and deliberately small. Anything unexpected returns null and
  // the form says the photo has no GPS — a parse failure never blocks a post.

  var EXIF_IFD = 0x8769, T_TAKEN = 0x9003;
  var GPS_IFD = 0x8825, T_LAT_REF = 1, T_LAT = 2, T_LNG_REF = 3, T_LNG = 4;
  // TIFF type sizes by type code: BYTE ASCII SHORT LONG RATIONAL SBYTE …
  var TYPE_SIZE = [0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8];
  var EXIF_MAGIC = 'Exif\u0000\u0000';

  function ascii(dv, off, n) {
    var s = '';
    for (var i = 0; i < n; i++) s += String.fromCharCode(dv.getUint8(off + i));
    return s;
  }

  // exifGPS walks the JPEG segment chain looking for APP1 "Exif\0\0" and
  // returns {lat, lng} in signed decimal degrees, or null.
  function exifGPS(buf) {
    var seg = exifSegment(buf);
    if (!seg) return null;
    try { return gpsFromTIFF(seg.dv, seg.base, seg.end); } catch (e) { return null; }
  }

  // exifTaken returns the camera's DateTimeOriginal as 'YYYY:MM:DD HH:MM:SS'
  // (its own wall clock, no zone), or null. It is for the display line only:
  // the server reads the file again and decides.
  function exifTaken(buf) {
    var seg = exifSegment(buf);
    if (!seg) return null;
    try {
      var dv = seg.dv, base = seg.base, end = seg.end;
      var order = dv.getUint16(base);
      if (order !== 0x4949 && order !== 0x4D4D) return null;
      var le = order === 0x4949;
      if (dv.getUint16(base + 2, le) !== 42) return null;
      var sub = findLong(dv, base, end, base + dv.getUint32(base + 4, le), le, EXIF_IFD);
      if (sub === null) return null;
      var e = entry(dv, base, end, base + sub, le, T_TAKEN);
      if (!e || e.type !== 2 || e.count < 19) return null;
      var t = ascii(dv, e.off, 19);
      return /^\d{4}:\d\d:\d\d \d\d:\d\d:\d\d$/.test(t) ? t : null;
    } catch (e) { return null; }
  }

  // photoAgeWords says how long before now a photo with no GPS of its own was
  // taken, when that is more than 20 minutes (the server's own line between a
  // camera shot and an old photo), else ''. taken is exifTaken's string, read as
  // the device's own clock: a hint, since the server reads it in the form's zone.
  function photoAgeWords(taken, hasGps, now) {
    if (!taken || hasGps) return '';
    var m = /^(\d{4}):(\d\d):(\d\d) (\d\d):(\d\d):(\d\d)$/.exec(taken);
    if (!m) return '';
    var ms = now - new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]).getTime();
    if (!(ms > 20 * 60000)) return '';
    var h = ms / 3600000;
    function pl(n, u) { return n + ' ' + u + (n === 1 ? '' : 's'); }
    if (h < 1) return pl(Math.round(ms / 60000), 'minute');
    if (h < 48) return pl(Math.round(h), 'hour');
    return pl(Math.round(h / 24), 'day');
  }

  // exifSegment finds the JPEG's APP1 "Exif\0\0" segment and returns the
  // DataView with the TIFF header's base and the segment's end, or null.
  function exifSegment(buf) {
    try {
      var dv = new DataView(buf);
      if (dv.byteLength < 4 || dv.getUint16(0) !== 0xFFD8) return null;   // not a JPEG
      var off = 2;
      while (off + 4 <= dv.byteLength) {
        if (dv.getUint8(off) !== 0xFF) { off++; continue; }               // resync
        var marker = dv.getUint8(off + 1);
        if (marker === 0xFF) { off++; continue; }                         // fill byte
        if (marker === 0x01 || (marker >= 0xD0 && marker <= 0xD9)) { off += 2; continue; }
        if (marker === 0xDA) return null;                                 // scan data: no APP1 left
        var len = dv.getUint16(off + 2);
        if (len < 2 || off + 2 + len > dv.byteLength) return null;        // cut off by our slice
        if (marker === 0xE1 && ascii(dv, off + 4, 6) === EXIF_MAGIC) {
          return { dv: dv, base: off + 10, end: off + 2 + len };
        }
        off += 2 + len;
      }
    } catch (e) { /* fall through to null — never block the form */ }
    return null;
  }

  function gpsFromTIFF(dv, base, end) {
    if (base + 8 > end) return null;
    var order = dv.getUint16(base);
    if (order !== 0x4949 && order !== 0x4D4D) return null;
    var le = order === 0x4949;                                            // "II" little-endian
    if (dv.getUint16(base + 2, le) !== 42) return null;
    var gps = findLong(dv, base, end, base + dv.getUint32(base + 4, le), le, GPS_IFD);
    if (gps === null) return null;
    var go = base + gps;
    var latRef = tagASCII(dv, base, end, go, le, T_LAT_REF),
        lngRef = tagASCII(dv, base, end, go, le, T_LNG_REF),
        lat = tagDMS(dv, base, end, go, le, T_LAT),
        lng = tagDMS(dv, base, end, go, le, T_LNG);
    if (lat === null || lng === null) return null;
    if (latRef === 'S') lat = -lat;
    if (lngRef === 'W') lng = -lng;
    if (lat < -90 || lat > 90 || lng < -180 || lng > 180) return null;
    if (lat === 0 && lng === 0) return null;                              // the camera meant "unknown"
    return { lat: lat, lng: lng };
  }

  // entry finds one IFD entry by tag and returns {type, count, off} with off
  // absolute in the DataView, or null.
  function entry(dv, base, end, ifd, le, tag) {
    if (ifd < base || ifd + 2 > end) return null;
    var n = dv.getUint16(ifd, le);
    if (ifd + 2 + n * 12 > end) return null;
    for (var i = 0; i < n; i++) {
      var e = ifd + 2 + i * 12;
      if (dv.getUint16(e, le) !== tag) continue;
      var type = dv.getUint16(e + 2, le), count = dv.getUint32(e + 4, le);
      var size = (TYPE_SIZE[type] || 0) * count;
      if (size === 0 || count > 0xFFFF) return null;
      // Up to 4 bytes live in the entry itself; anything larger is an offset
      // from the TIFF header — either can point past the slice we read.
      var vo = size <= 4 ? e + 8 : base + dv.getUint32(e + 8, le);
      if (vo < base || vo + size > end) return null;
      return { type: type, count: count, off: vo };
    }
    return null;
  }

  function findLong(dv, base, end, ifd, le, tag) {
    var e = entry(dv, base, end, ifd, le, tag);
    return e ? dv.getUint32(e.off, le) : null;
  }

  function tagASCII(dv, base, end, ifd, le, tag) {
    var e = entry(dv, base, end, ifd, le, tag);
    if (!e || e.type !== 2) return '';
    return ascii(dv, e.off, e.count).replace(/\u0000+$/, '').trim().toUpperCase();
  }

  // tagDMS reads three RATIONALs (degrees, minutes, seconds) as a positive
  // decimal degree; the sign comes from the matching Ref tag.
  function tagDMS(dv, base, end, ifd, le, tag) {
    var e = entry(dv, base, end, ifd, le, tag);
    if (!e || e.type !== 5 || e.count < 3) return null;
    var out = 0, scale = [1, 60, 3600];
    for (var i = 0; i < 3; i++) {
      var num = dv.getUint32(e.off + i * 8, le), den = dv.getUint32(e.off + i * 8 + 4, le);
      if (den === 0) { if (num !== 0) return null; continue; }
      out += (num / den) / scale[i];
    }
    return out;
  }

  // --- the form -------------------------------------------------------------

  // ladderChoice is the source the form pre-selects: photo GPS, else the phone,
  // else the checkpoint, else nothing. It never answers "none": No pin is a
  // choice the driver makes, and sent on its own it would beat every position
  // the server holds, the KATE's simulated car included.
  function ladderChoice(hasExif, hasFix, hasCheckpoint) {
    if (hasExif) return 'exif';
    if (hasFix) return 'browser';
    return hasCheckpoint ? 'checkpoint' : '';
  }

  // uploadingLabel is what the submit button says while the post is on its way:
  // a phone photo can take several seconds, and a button that does nothing reads
  // as a form that did not work.
  function uploadingLabel(starting, hasPhoto) {
    if (starting) return 'Starting the drive\u2026';
    return 'Posting\u2026';
  }

  // paintThenSend sends the form only once the new label is on the screen.
  // Safari can stop drawing the moment a form submits, which left the button
  // unchanged for the whole upload. Two frames guarantee one paint; the timer
  // covers a page that gets no frames at all.
  function paintThenSend(raf, later, send) {
    var sent = false;
    var go = function () { if (!sent) { sent = true; send(); } };
    raf(function () { raf(go); });
    later(go);
  }

  // askLocation asks geo (navigator.geolocation) for the phone's position at
  // once and reports it as {lat, lng, acc} (lat and lng to 4 dp, acc in
  // metres), or the error. Without a geolocation it reports an error, so the
  // caller's "off" path runs. It returns whether a request was made. fresh
  // asks for a high-accuracy fix that may not come from the cache: the one
  // taken when the page opened can be minutes old by the time a photo is.
  function askLocation(geo, ok, fail, fresh) {
    if (!geo) { fail({ code: 0 }); return false; }
    geo.getCurrentPosition(function (p) {
      var c = p.coords;
      ok({ lat: c.latitude.toFixed(4), lng: c.longitude.toFixed(4), acc: Math.round(c.accuracy || 0) });
    }, fail, { enableHighAccuracy: !!fresh, timeout: 8000, maximumAge: fresh ? 0 : 60000 });
    return true;
  }

  // carriesPhoto says whether a post type's button is the file picker. A note
  // is words only; every other type is posted with the photo that was picked.
  function carriesPhoto(kind) { return kind !== 'note'; }

  // noteBlocked is true when a words-only post has no words: nothing is sent,
  // and the page says to type a title or a note first.
  function noteBlocked(title, body) {
    return !String(title || '').trim() && !String(body || '').trim();
  }

  // autoSubmit: a photo (or a note) is posted the moment it is chosen unless
  // the driver has opened More options and changed something in it. Then the
  // Post button is how a careful post is made.
  function autoSubmit(moreOpen, dirty) { return !(moreOpen && dirty); }

  // changedInMore: a real tap or keystroke on a control inside More options.
  // Fuzz This sits outside it, so ticking it never turns the one tap off.
  function changedInMore(moreEl, target, trusted) {
    return !!trusted && !!moreEl && !!target && moreEl.contains(target);
  }

  var FIX_WAIT_MS = 2000;           // the most a post waits for the phone's position

  // sendDecision says what a chosen photo does next: 'hold' (the driver posts
  // it with the Post button), 'wait' (the photo is still being read, or the
  // phone has not answered yet), or 'send'. The wait is for at most FIX_WAIT_MS
  // after the pick; past that the post goes without it and the server falls
  // back on its own.
  function sendDecision(st) {
    if (!st.auto) return 'hold';
    if (st.elapsed >= FIX_WAIT_MS) return 'send';
    if (!st.exifDone || st.fixNeeded) return 'wait';
    return 'send';
  }

  // locationReason is the plain reason the phone's position is not on offer.
  // Browsers give a position only to an https page, so that is said first.
  function locationReason(secure, code) {
    if (secure === false) return 'this page is not HTTPS, so the phone will not share it';
    return code === 1 ? 'denied' : 'no fix';
  }

  // simApplies is whether a simulated car stands in for the phone: one is
  // running (data-sim="1") and the Start form has not chosen Real GPS
  // (start_source "gps"), which stops the car on the server and asks the phone.
  function simApplies(dataSim, startSource) {
    return dataSim === '1' && startSource !== 'gps';
  }

  if (typeof document === 'undefined') {                                  // node, for the parser check
    if (typeof module !== 'undefined' && module.exports) module.exports = { simApplies: simApplies, paintThenSend: paintThenSend, exifGPS: exifGPS, exifTaken: exifTaken, photoAgeWords: photoAgeWords, askLocation: askLocation, ladderChoice: ladderChoice, uploadingLabel: uploadingLabel, carriesPhoto: carriesPhoto, noteBlocked: noteBlocked, autoSubmit: autoSubmit, changedInMore: changedInMore, sendDecision: sendDecision, FIX_WAIT_MS: FIX_WAIT_MS, locationReason: locationReason };
    return;
  }

  var $ = function (id) { return document.getElementById(id); };
  var photo = $('f-photo'), exSt = $('exif-status'), geoSt = $('geo-status'),
      rExif = $('p-exif'), rBrow = $('p-brow'), rCp = $('p-cp'), rNone = $('p-none'),
      exNote = $('p-exif-note'), cpNote = $('p-cp-note'),
      fuzz = $('f-fuzz'), fuzzSet = $('f-fuzzset'), says = $('pin-publishes'),
      la = $('f-lat'), ln = $('f-lng'), ac = $('f-acc'),
      pla = $('f-plat'), pln = $('f-plng'), cpSel = $('f-cp'), pinAuto = $('f-pinauto');
  if (!rExif || !rBrow || !rCp || !rNone || !fuzz || !fuzzSet || !says) return;

  var EXIF_SLICE = 256 * 1024;      // the APP1 segment lives at the head of the file
  var CELL = 0.01;                  // must match store.go fuzzGrid
  var NEAR_KM = 1.0;                // must match store.go privateRadiusKm
  var cells = window.RT_PRIVATE || [];
  var precision = window.RT_PIN_PRECISION || 'snap';
  var exif = null, fix = null, touched = false, noExif = false, taken = null;
  // A simulated drive (data-sim="1", set by the server while one runs) is the
  // phone: the server pins the post from its own copy of the car, so the page
  // never asks the browser and never holds a coordinate to post back.
  var formEl = $('post-form'), brName = $('p-brow-name');
  var dataSim = formEl ? formEl.getAttribute('data-sim') : null;
  function startSource() {
    var r = document.querySelector('input[name="start_source"]:checked');
    return r ? r.value : '';
  }
  var simOn = simApplies(dataSim, startSource());

  function snap(v) { return Math.round(Math.round(v / CELL) * CELL * 1000) / 1000; }

  function km(aLat, aLng, bLat, bLng) {
    var R = 6371, rad = Math.PI / 180;
    var dLat = (bLat - aLat) * rad, dLng = (bLng - aLng) * rad;
    var h = Math.sin(dLat / 2) * Math.sin(dLat / 2) +
            Math.cos(aLat * rad) * Math.cos(bLat * rad) * Math.sin(dLng / 2) * Math.sin(dLng / 2);
    return 2 * R * Math.asin(Math.sqrt(h));
  }

  // nearPrivate mirrors store.go nearPrivate. The server decides for itself;
  // if the two ever disagree the server wins and this line was only a guess.
  function nearPrivate(lat, lng) {
    var best = null, bestKm = Infinity;
    for (var i = 0; i < cells.length; i++) {
      var c = cells[i], d = km(lat, lng, c.lat, c.lng);
      var sameCell = snap(lat) === c.lat && snap(lng) === c.lng;
      if (!sameCell && d >= NEAR_KM) continue;
      if (d < bestKm) { best = c; bestKm = d; }
    }
    return best;
  }

  function fmt(lat, lng) { return Number(lat).toFixed(4) + ', ' + Number(lng).toFixed(4); }

  // point returns the coordinates the chosen source would pin, or null.
  function point() {
    if (rExif.checked && exif) return { lat: exif.lat, lng: exif.lng, raw: true };
    if (rBrow.checked && fix) return { lat: +fix.lat, lng: +fix.lng, raw: true };
    if (rCp.checked) {
      var o = cpSel && cpSel.options[cpSel.selectedIndex];
      if (o && o.value) return { cp: o.textContent.trim(), raw: false };
    }
    return null;
  }

  // ladder pre-selects the source the server would pick if nobody chose:
  // photo GPS, else the phone, else the checkpoint. Only until the operator
  // touches the radio — after that their choice stands.
  function ladder() {
    if (touched) return;
    if (oldWords()) {                 // the phone is not where an old photo was taken
      rExif.checked = rBrow.checked = rCp.checked = rNone.checked = false;
      return;
    }
    var pick = ladderChoice(!!exif, !!fix || simOn, !!(cpSel && cpSel.value));
    rExif.checked = pick === 'exif';
    rBrow.checked = pick === 'browser';
    rCp.checked = pick === 'checkpoint';
    rNone.checked = false;
  }

  // oldWords: how long ago the chosen photo was taken, when it has no GPS and
  // is older than 20 minutes; else ''. Such a photo is pinned by the server from
  // the car's own trail at that time, or not at all, never from the phone.
  function oldWords() { return photoAgeWords(taken, !!exif, Date.now()); }

  function refresh(fromToggle) {
    rExif.disabled = !exif;
    rBrow.disabled = !fix && !simOn;
    rCp.disabled = !(cpSel && cpSel.value);
    if (rExif.disabled && rExif.checked) rExif.checked = false;
    if (rBrow.disabled && rBrow.checked) rBrow.checked = false;
    if (rCp.disabled && rCp.checked) rCp.checked = false;
    ladder();

    if (cpNote && cpSel) {
      var o = cpSel.options[cpSel.selectedIndex];
      cpNote.textContent = o && o.value ? '— ' + o.textContent.trim() : '— none picked';
    }
    // Hidden fields: the browser fix always rides along (the server uses it
    // only when it is the chosen source, or when the ladder reaches it), and
    // the photo's parsed point goes up for the record, never as the pin.
    if (la) { la.value = fix ? fix.lat : ''; ln.value = fix ? fix.lng : ''; ac.value = fix ? fix.acc : ''; }
    if (pla) { pla.value = exif ? exif.lat.toFixed(4) : ''; pln.value = exif ? exif.lng.toFixed(4) : ''; }
    // pin_auto says the pin source on the radios is only what this page
    // pre-selected, not a choice: the server tells the two apart by it.
    if (pinAuto) pinAuto.value = touched ? '' : '1';

    if (oldWords() && !touched) {
      fuzz.disabled = true;
      fuzzSet.value = '1';
      says.textContent = 'publishes as: taken ' + oldWords() + ' ago, so pinned where the car’s trail was then, or left off the map if the trail has nothing; it will not check in a stop';
      return;
    }

    if (simOn && rBrow.checked) {
      fuzz.disabled = true;
      fuzzSet.value = '1';
      says.textContent = 'publishes as: the simulated position, placed by the server';
      return;
    }
    var p = point(), near = p && p.raw ? nearPrivate(p.lat, p.lng) : null;
    fuzz.disabled = !(p && p.raw);
    if (!fromToggle) fuzz.checked = !!near && precision !== 'exact';
    fuzzSet.value = '1';              // from here on the toggle's state is deliberate

    if (!p) {
      says.textContent = rNone.checked
        ? 'publishes as: no pin — this post stays off the map'
        : 'publishes as: no pin — nothing to pin yet';
      return;
    }
    if (!p.raw) {
      says.textContent = 'publishes as: ' + p.cp + ' — the checkpoint’s own point';
      return;
    }
    if (fuzz.checked) {
      says.textContent = near
        ? 'publishes as: near ' + near.name + ' — a 1 km cell, not the point (this is a private place)'
        : 'publishes as: ' + fmt(snap(p.lat), snap(p.lng)) + ' — a 1 km cell, not the point';
      return;
    }
    says.textContent = near
      ? 'publishes as: ' + fmt(p.lat, p.lng) + ' — the exact point, and it is at a private place (' + near.name + ')'
      : 'publishes as: ' + fmt(p.lat, p.lng) + ' — the exact point, not a private place';
  }

  [rExif, rBrow, rCp, rNone].forEach(function (r) {
    r.addEventListener('change', function () { touched = true; refresh(false); });
  });
  fuzz.addEventListener('change', function () { refresh(true); });
  if (cpSel) cpSel.addEventListener('change', function () { refresh(false); });

  // --- one tap ---------------------------------------------------------------
  // A button per post type. A type that carries a photo opens the file picker,
  // and the photo is posted the moment it is chosen; a note posts on the tap.
  // Only a change the driver made inside More options turns that off: then the
  // Post button there is how the post is sent.
  var postForm = photo && photo.form;
  var more = $('more-options'), btnPost = $('btn-post'), needEl = $('text-need'),
      titleEl = $('f-title'), bodyEl = $('f-body');
  var kindEl = null, chosenBtn = null, dirty = false;
  var pickStart = 0, exifDone = true, freshPending = false;
  var sentButton = null, sentLabel = '';

  function moreOpen() { return !!more && more.open; }
  // fixNeeded: the fresh position asked for at the pick has not come back.
  function fixNeeded() { return !simOn && freshPending; }
  if (more) {
    // Only a real tap or keystroke counts; the page's own defaults never do.
    ['input', 'change'].forEach(function (t) {
      more.addEventListener(t, function (e) { if (changedInMore(more, e.target, e.isTrusted)) dirty = true; });
    });
  }

  function formButtons() { return [].slice.call(postForm.querySelectorAll('button[type=submit]')); }

  // sendNow says the post is on its way and sends it once the new label is on
  // the screen. Every button is off, so a second tap cannot send it twice; they
  // are restored if the browser brings this page back from its cache.
  function sendNow(b) {
    sentButton = b; sentLabel = b.textContent;
    b.textContent = uploadingLabel(b.id === 'btn-start');
    formButtons().forEach(function (x) { x.disabled = true; });
    paintThenSend(function (f) { window.requestAnimationFrame(f); },
      function (f) { setTimeout(f, 200); },
      function () { postForm.submit(); });
  }

  // maybeSend runs once the chosen photo has been read, and again whenever the
  // phone answers, until the photo goes or the wait is over.
  function maybeSend() {
    if (!chosenBtn || !photo.files || !photo.files.length) return;
    var d = sendDecision({ auto: autoSubmit(moreOpen(), dirty), exifDone: exifDone,
      fixNeeded: fixNeeded(), elapsed: Date.now() - pickStart });
    if (d === 'send') sendNow(chosenBtn);
    else if (d === 'wait') setTimeout(maybeSend, 100);
    else if (btnPost) btnPost.focus();
  }

  if (postForm && $('post-types')) {
    kindEl = document.createElement('input');
    kindEl.type = 'hidden';
    postForm.appendChild(kindEl);
    [].slice.call(document.querySelectorAll('.kind-btn')).forEach(function (btn) {
      btn.addEventListener('click', function (ev) {
        ev.preventDefault();
        chosenBtn = btn;
        kindEl.name = 'kind';
        kindEl.value = btn.value;
        if (needEl) needEl.hidden = true;
        if (carriesPhoto(btn.value)) { photo.click(); return; }       // the photo's pick posts it
        if (noteBlocked(titleEl && titleEl.value, bodyEl && bodyEl.value)) {
          if (needEl) needEl.hidden = false;
          if (titleEl) titleEl.focus();
          return;
        }
        if (autoSubmit(moreOpen(), dirty)) sendNow(btn);
        else if (btnPost) btnPost.focus();
      });
    });
    [titleEl, bodyEl].forEach(function (e) {
      if (e && needEl) e.addEventListener('input', function () { needEl.hidden = true; });
    });
  }

  if (photo) {
    photo.addEventListener('change', function () {
      exif = null;
      noExif = false;
      taken = null;
      pickStart = Date.now();
      var f = photo.files && photo.files[0];
      if (!f) {
        exifDone = true;
        exSt.textContent = 'photo GPS: no file picked';
        exNote.textContent = '— no file picked';
        refresh(false);
        return;
      }
      exifDone = false;
      exSt.textContent = 'photo GPS: reading…';
      var fr = new FileReader();
      fr.onerror = function () {
        exSt.textContent = 'photo GPS: could not read this file';
        exNote.textContent = '— unreadable';
        exifDone = true;
        refresh(false);
        maybeSend();
      };
      fr.onload = function () {
        exif = exifGPS(fr.result);
        taken = exifTaken(fr.result);
        if (exif) {
          exSt.textContent = 'photo GPS: ' + fmt(exif.lat, exif.lng);
          exNote.textContent = '— ' + fmt(exif.lat, exif.lng);
        } else {
          noExif = true;
          sayNoExif();
          exNote.textContent = '— none, normal for a camera shot';
        }
        exifDone = true;
        refresh(false);
        maybeSend();
      };
      // Slice, never the whole file: a 25 MB JPEG read into an ArrayBuffer on
      // a phone is exactly the kind of allocation that cost four posts on
      // 2026-09-02.
      fr.readAsArrayBuffer(f.slice(0, Math.min(EXIF_SLICE, f.size)));
      askFix(true);                   // the camera's position is the phone's, now
      maybeSend();                    // waits for the read and the fix, at most FIX_WAIT_MS
    });
  }

  // The Post and Start buttons, and Enter in a field, send as they always did.
  if (postForm) {
    postForm.addEventListener('submit', function (e) {
      var b = e.submitter || postForm.querySelector('button[type=submit]:not([hidden])');
      if (!b) return;
      e.preventDefault();
      sendNow(b);
    });
    window.addEventListener('pageshow', function () {
      if (sentButton) { sentButton.textContent = sentLabel; sentButton = null; }
      formButtons().forEach(function (x) { x.disabled = false; });
    });
  }

  // The phone's location is asked for the moment the form opens, never only
  // when a radio is picked: a camera photo carries no GPS, and the fix has to
  // be in the hidden fields before the photo is posted. It is asked again,
  // fresh, when a photo is chosen; the earlier fix stands until that arrives.
  var secure = window.isSecureContext;
  // Safari strips GPS from a web camera capture, so a photo with none is the
  // normal case on the road: the line says what will pin it, not that it failed.
  function sayNoExif() {
    if (!noExif) return;
    if (oldWords()) {
      exSt.textContent = 'No GPS in this photo, and it was taken ' + oldWords() + ' ago, so the phone’s location is not used. It is pinned where the car’s trail was then, or left off the map, and it will not check in a stop. Choose a pin below to override the pin.';
      return;
    }
    exSt.textContent = 'No GPS in this photo, normal for a camera shot. ' + (simOn
      ? 'The simulated car will pin it unless you choose another pin below.'
      : fix
        ? 'Your phone\u2019s location will pin it unless you choose another pin below.'
        : 'The phone has not shared its location, so choose a pin below.');
  }
  function onFix(f) {
    fix = f;
    freshPending = false;
    sayNoExif();
    if (geoSt) geoSt.textContent = 'location: on (±' + fix.acc + ' m)';
    refresh(false);
    maybeSend();
  }
  function onNoFix(e, fresh) {
    freshPending = false;
    if (fresh && fix) {
      if (geoSt) geoSt.textContent = 'location: on (±' + fix.acc + ' m), could not refresh';
      maybeSend();
      return;
    }
    fix = null;
    sayNoExif();
    if (geoSt) geoSt.textContent = 'location: off — ' + locationReason(secure, e.code);
    refresh(false);
    maybeSend();
  }
  function askFix(fresh) {
    if (simOn) return;
    if (geoSt) geoSt.textContent = fix ? 'location: on (±' + fix.acc + ' m), refreshing…' : 'location: asking…';
    if (fresh) freshPending = true;
    askLocation(navigator.geolocation, onFix, function (e) { onNoFix(e, fresh); }, fresh);
  }

  // Start mode opens on the photo alone. "Post something else" opens the rest.
  var other = $('other-link');
  if (other) {
    other.addEventListener('click', function (ev) {
      ev.preventDefault();
      ['post-types', 'post-text', 'form-rest', 'start-fieldset'].forEach(function (id) { var e = $(id); if (e) e.hidden = false; });
      if (postForm) postForm.classList.add('one-tap');
      ['btn-start', 'other-link'].forEach(function (id) { var e = $(id); if (e) e.hidden = true; });
      var h = document.querySelector('h1'); if (h) h.textContent = 'Post a Photo';
      var jp = document.querySelector('input[name="milestone_id"][value=""]'); if (jp) jp.checked = true;
    });
  }

  var phoneName = brName ? brName.textContent : '';
  function showSim() {
    if (brName) brName.textContent = 'Simulated position';
    if (geoSt) geoSt.textContent = '\u2014 the pretend car, not the phone';
    refresh(false);
  }
  // Real GPS at Start, with a car running: the server stops the car, so the
  // page asks the phone as it would with none running.
  Array.prototype.forEach.call(document.querySelectorAll('input[name="start_source"]'), function (r) {
    r.addEventListener('change', function () {
      var was = simOn;
      simOn = simApplies(dataSim, startSource());
      if (simOn === was) return;
      if (simOn) { showSim(); return; }
      if (brName) brName.textContent = phoneName;
      askFix(false);
      refresh(false);
    });
  });
  if (simOn) {
    showSim();
    return;
  }
  if (geoSt && secure === false) geoSt.textContent = 'location: off — ' + locationReason(false, 1);
  else if (geoSt && navigator.geolocation) geoSt.textContent = 'location: asking…';
  else if (geoSt) geoSt.textContent = 'location: off';
  refresh(false);
  askLocation(navigator.geolocation, onFix, function (e) { onNoFix(e, false); }, false);
})();
