(function () {
  if (window.__qzSupportLoaded) return;
  window.__qzSupportLoaded = true;

  var script = document.currentScript;
  var origin = 'https://q.vbitai.com';
  try {
    if (script && script.src) origin = new URL(script.src).origin;
  } catch (e) {}
  var appId = '';
  var cardKey = '';
  try {
    if (script) {
      appId = (script.getAttribute('data-app-id') || script.getAttribute('data-app') || '').trim();
      cardKey = (script.getAttribute('data-card-key') || script.getAttribute('data-key') || '').trim();
    }
  } catch (e) {}

  var css = document.createElement('style');
  css.textContent = ''
    + '.qz-cs-fab{position:fixed;right:22px;bottom:22px;width:58px;height:58px;border-radius:50%;border:0;cursor:pointer;'
    + 'background:linear-gradient(145deg,#3b82f6,#1d4ed8);color:#fff;display:flex;align-items:center;justify-content:center;'
    + 'box-shadow:0 12px 32px rgba(37,99,235,.34);z-index:2147483000;transition:transform .18s ease,box-shadow .18s ease;}'
    + '.qz-cs-fab:hover{transform:translateY(-2px) scale(1.04);box-shadow:0 16px 38px rgba(37,99,235,.42);}'
    + '.qz-cs-fab svg{width:27px;height:27px;}'
    + '.qz-cs-fab .qz-cs-badge{position:absolute;top:-3px;right:-3px;min-width:18px;height:18px;padding:0 5px;border-radius:9px;'
    + 'background:#ef4444;color:#fff;font-size:11px;line-height:18px;font-weight:700;box-shadow:0 2px 8px rgba(21,55,110,.25);display:none;}'
    + '.qz-cs-panel{position:fixed;right:22px;bottom:92px;width:390px;height:590px;max-width:calc(100vw - 24px);max-height:calc(100vh - 112px);'
    + 'background:#f4f8fe;border-radius:22px;overflow:hidden;z-index:2147483000;border:1px solid rgba(255,255,255,.9);'
    + 'box-shadow:0 28px 70px rgba(21,55,110,.24);display:none;transform-origin:bottom right;animation:qzCsIn .2s ease;}'
    + '@keyframes qzCsIn{from{opacity:0;transform:translateY(10px) scale(.97);}to{opacity:1;transform:none;}}'
    + '.qz-cs-panel.open{display:block;}'
    + '.qz-cs-panel iframe{width:100%;height:100%;border:0;display:block;background:#f4f8fe;}'
    + '.qz-cs-close{position:absolute;top:10px;right:10px;width:30px;height:30px;border-radius:50%;border:1px solid rgba(12,27,51,.12);'
    + 'background:rgba(255,255,255,.9);color:#0c1b33;font-size:16px;line-height:1;cursor:pointer;z-index:2;display:flex;align-items:center;justify-content:center;'
    + 'box-shadow:0 4px 12px rgba(21,55,110,.1);}'
    + '.qz-cs-close:hover{color:#1d4ed8;background:#eef6ff;border-color:rgba(37,99,235,.3);}'
    + '@media (max-width:560px){.qz-cs-fab{right:16px;bottom:16px;width:54px;height:54px;}'
    + '.qz-cs-panel{right:0;bottom:0;width:100vw;height:100vh;height:100dvh;max-width:none;max-height:none;border-radius:0;border:0;}}';
  document.head.appendChild(css);

  var fab = document.createElement('button');
  fab.type = 'button';
  fab.className = 'qz-cs-fab';
  fab.setAttribute('aria-label', '在线客服');
  fab.title = '在线客服';
  fab.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">'
    + '<path d="M21 11.5a8.38 8.38 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.38 8.38 0 0 1-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.38 8.38 0 0 1 3.8-.9h.5a8.48 8.48 0 0 1 8 8v.5z"/>'
    + '<path d="M8.5 11.5h.01M12 11.5h.01M15.5 11.5h.01"/></svg>'
    + '<span class="qz-cs-badge">1</span>';

  var panel = document.createElement('div');
  panel.className = 'qz-cs-panel';
  var closeBtn = document.createElement('button');
  closeBtn.type = 'button';
  closeBtn.className = 'qz-cs-close';
  closeBtn.setAttribute('aria-label', '关闭客服');
  closeBtn.innerHTML = '&times;';
  panel.appendChild(closeBtn);

  var iframe = null;
  function ensureFrame() {
    if (iframe) return;
    iframe = document.createElement('iframe');
    iframe.title = '在线客服';
    iframe.allow = 'clipboard-write';
    iframe.src = origin + '/kefu?embed=1&origin=' + encodeURIComponent(location.origin || '')
      + (appId ? '&app_id=' + encodeURIComponent(appId) : '')
      + (cardKey ? '&card_key=' + encodeURIComponent(cardKey) : '');
    panel.insertBefore(iframe, closeBtn);
  }

  function open() {
    ensureFrame();
    panel.classList.add('open');
    var badge = fab.querySelector('.qz-cs-badge');
    if (badge) badge.style.display = 'none';
  }
  function close() { panel.classList.remove('open'); }
  function toggle() { panel.classList.contains('open') ? close() : open(); }

  fab.addEventListener('click', toggle);
  closeBtn.addEventListener('click', close);
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && panel.classList.contains('open')) close();
  });

  document.body.appendChild(panel);
  document.body.appendChild(fab);

  window.QizhiSupport = { open: open, close: close, toggle: toggle };
})();
