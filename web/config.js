// Desktop app: nothing to set. On the web (vfr-metar-map.vercel.app) this loads
// the web settings (window.VFR_WEB) from the site's /api/webconfig.
if(!/^(127\.0\.0\.1|localhost|\[::1\])$/.test(location.hostname))document.write('<script src="/api/webconfig"><\/script>');
