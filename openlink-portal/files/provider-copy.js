(function () {
  'use strict';
  if (window.__openlinkProviderCopyBound) return;
  window.__openlinkProviderCopyBound = true;

  async function copyText(value) {
    if (window.isSecureContext && navigator.clipboard &&
        typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(value);
      return;
    }

    // Clipboard API is unavailable on many HTTP captive-portal pages.
    var field = document.createElement('textarea');
    field.value = value;
    field.setAttribute('readonly', 'readonly');
    field.setAttribute('aria-hidden', 'true');
    field.style.position = 'fixed';
    field.style.left = '-10000px';
    field.style.top = '0';
    field.style.opacity = '0';
    document.body.appendChild(field);
    field.focus();
    field.select();
    field.setSelectionRange(0, field.value.length);

    var copied = false;
    try {
      copied = document.execCommand('copy');
    } finally {
      field.remove();
    }
    if (!copied) throw new Error('Clipboard access was blocked');
  }

  document.addEventListener('click', async function (event) {
    var target = event.target;
    if (target && target.nodeType !== 1) target = target.parentElement;
    var button = target && target.closest
      ? target.closest('[data-openlink-copy="1"]')
      : null;
    if (!button || button.disabled) return;
    event.preventDefault();

    var value = button.getAttribute('data-copy-value');
    if (typeof value !== 'string') return;

    var originalLabel = button.textContent;
    var status = button.parentElement
      ? button.parentElement.querySelector('[data-openlink-copy-status]')
      : null;
    button.disabled = true;
    button.textContent = 'Copying…';

    try {
      await copyText(value);
      button.textContent = 'Copied / কপি হয়েছে';
      if (status) status.textContent = 'Copied to clipboard / কপি করা হয়েছে';
    } catch (_) {
      button.textContent = 'Copy unavailable';
      if (status) status.textContent = 'Copy was blocked. Please select and copy the text manually.';
    } finally {
      window.setTimeout(function () {
        button.disabled = false;
        button.textContent = originalLabel;
        if (status) status.textContent = '';
      }, 2200);
    }
  });
})();
