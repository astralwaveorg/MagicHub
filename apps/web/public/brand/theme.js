// Apply the saved preference before the first paint. Old "system" preferences use dark.
try {
  document.documentElement.dataset.theme = localStorage.getItem('mh-theme') === 'light' ? 'light' : 'dark';
} catch { /* The HTML default also works when storage is unavailable. */ }
