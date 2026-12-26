// The button for the visitor's own computer is the red one. Without this script it is Windows.
if (/Mac/.test(navigator.platform) && navigator.maxTouchPoints < 2) document.documentElement.classList.add('am-mac');
