/* Leovpn — Frontend */
(function () {
  'use strict';

  function go() {
    if (window.go && window.go.App) return window.go.App;
    if (window.go && window.go.app) return window.go.app;
    return window.go;
  }

  function formatSpeed(bytesPerSec) {
    if (bytesPerSec >= 1024 * 1024) return (bytesPerSec / (1024 * 1024)).toFixed(2) + ' MB/s';
    if (bytesPerSec >= 1024) return (bytesPerSec / 1024).toFixed(2) + ' KB/s';
    return bytesPerSec + ' B/s';
  }

  function formatDuration(sec) {
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    const s = Math.floor(sec % 60);
    return [h, m, s].map(function (v) { return String(v).padStart(2, '0'); }).join(':');
  }

  /* --- Theme system --- */
  function getSystemTheme() {
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  }

  function applyTheme(theme) {
    var doc = document.documentElement;
    if (theme === 'system') {
      doc.removeAttribute('data-theme');
    } else {
      doc.setAttribute('data-theme', theme);
    }
  }

  function initTheme() {
    var g = go();
    if (!g || !g.GetTheme) return;
    g.GetTheme().then(function (saved) {
      applyTheme(saved || 'system');
      if (saved === 'system') {
        var mq = window.matchMedia('(prefers-color-scheme: light)');
        if (mq.addEventListener) mq.addEventListener('change', function () { applyTheme('system'); });
      }
    });
  }

  function setTheme(theme) {
    var g = go();
    if (!g || !g.SetTheme) return;
    g.SetTheme(theme);
    applyTheme(theme);
    closeThemeMenu();
  }

  function openThemeMenu() {
    document.getElementById('themeMenu').classList.remove('hidden');
  }

  function closeThemeMenu() {
    document.getElementById('themeMenu').classList.add('hidden');
  }

  document.addEventListener('click', function (e) {
    if (!e.target.closest('.theme-dropdown-wrap')) closeThemeMenu();
  });

  /* --- Profiles --- */
  async function loadProfiles() {
    var g = go();
    if (!g || !g.ProfileList) return;
    var list = await g.ProfileList();
    var sel = document.getElementById('profileSelect');
    sel.innerHTML = '<option value="">Select profile</option>';
    (list || []).forEach(function (p) {
      var opt = document.createElement('option');
      opt.value = p.id;
      opt.textContent = p.name + (p.is_default ? ' (default)' : '');
      sel.appendChild(opt);
    });
    document.getElementById('btnConnect').disabled = !(list && list.length > 0);
  }

  async function connect() {
    var g = go();
    var profileId = document.getElementById('profileSelect').value;
    if (!profileId || !g || !g.Connect) return;
    var mode = document.querySelector('input[name="mode"]:checked').value;
    try {
      await g.Connect(profileId, mode);
      document.getElementById('btnConnect').classList.add('hidden');
      document.getElementById('btnDisconnect').classList.remove('hidden');
      updateStatusUI('connecting', 'Connecting...');
    } catch (e) {
      updateStatusUI('error', 'Error: ' + (e.message || e));
    }
  }

  async function disconnect() {
    var g = go();
    if (!g || !g.Disconnect) return;
    await g.Disconnect();
    document.getElementById('btnConnect').classList.remove('hidden');
    document.getElementById('btnConnect').classList.remove('connected');
    document.getElementById('btnDisconnect').classList.add('hidden');
    updateStatusUI('disconnected', 'Disconnected');
  }

  function updateStatusUI(state, text) {
    var ind = document.getElementById('statusIndicator');
    var statusEl = document.getElementById('connectionStatus');
    ind.className = 'status-indicator status-' + state;
    statusEl.textContent = text;
    var btnConnect = document.getElementById('btnConnect');
    var btnDisconnect = document.getElementById('btnDisconnect');
    if (state === 'connected') {
      btnConnect.classList.add('hidden');
      btnConnect.classList.add('connected');
      btnDisconnect.classList.remove('hidden');
    } else if (state === 'disconnected' || state === 'error') {
      btnConnect.classList.remove('hidden');
      btnConnect.classList.remove('connected');
      btnDisconnect.classList.add('hidden');
    }
  }

  function refreshState() {
    var g = go();
    if (!g || !g.VPNState) return;
    g.VPNState().then(function (state) {
      if (state === 'connected') {
        updateStatusUI('connected', 'Connected');
      } else if (state === 'connecting' || state === 'reconnecting') {
        updateStatusUI('connecting', state === 'reconnecting' ? 'Reconnecting...' : 'Connecting...');
      } else if (state === 'error') {
        updateStatusUI('error', 'Error');
      } else {
        updateStatusUI('disconnected', 'Disconnected');
      }
    });
  }

  function refreshStats() {
    var g = go();
    if (!g || !g.TrafficStats) return;
    g.TrafficStats().then(function (stats) {
      document.getElementById('speedDown').textContent = formatSpeed(stats.download_speed_bps || 0);
      document.getElementById('speedUp').textContent = formatSpeed(stats.upload_speed_bps || 0);
      document.getElementById('duration').textContent = formatDuration(stats.session_duration_sec || 0);
    });
    if (g.GetPublicIP) g.GetPublicIP().then(function (ip) {
      document.getElementById('publicIP').textContent = ip || '—';
    });
  }

  function escapeHtml(s) {
    var div = document.createElement('div');
    div.textContent = s;
    return div.innerHTML;
  }

  function refreshLogs() {
    var g = go();
    if (!g || !g.LogGetEntries) return;
    var level = document.getElementById('logLevel').value;
    g.LogGetEntries(level, 200).then(function (entries) {
      var container = document.getElementById('logContainer');
      var html = (entries || []).slice(-100).map(function (e) {
        var t = e.time ? new Date(e.time).toLocaleTimeString() : '';
        return '<div class="log-entry"><span class="time">' + t + '</span> <span class="level ' + (e.level || '') + '">[' + (e.level || '') + ']</span> ' + escapeHtml(e.message || '') + '</div>';
      }).join('');
      container.innerHTML = html;
      container.scrollTop = container.scrollHeight;
    });
  }

  async function init() {
    initTheme();

    var g = go();
    if (!g) return;

    if (g.IsAdmin) {
      var isAdmin = await g.IsAdmin();
      if (!isAdmin) {
        document.getElementById('adminWarning').classList.remove('hidden');
        document.getElementById('btnAdmin').classList.remove('hidden');
      }
    }
    document.getElementById('btnAdmin').addEventListener('click', function () {
      if (g.RequestAdmin) g.RequestAdmin();
    });

    document.getElementById('btnTheme').addEventListener('click', function (e) {
      e.stopPropagation();
      var menu = document.getElementById('themeMenu');
      var open = menu.classList.toggle('hidden');
      if (!open) {
        menu.querySelectorAll('.dropdown-item').forEach(function (el) { el.classList.remove('active'); });
        g.GetTheme().then(function (t) {
          var cur = menu.querySelector('[data-theme="' + (t || 'system') + '"]');
          if (cur) cur.classList.add('active');
        });
      }
    });
    document.querySelectorAll('#themeMenu [data-theme]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        setTheme(btn.getAttribute('data-theme'));
      });
    });

    await loadProfiles();

    document.getElementById('btnConnect').addEventListener('click', connect);
    document.getElementById('btnDisconnect').addEventListener('click', disconnect);

    document.getElementById('btnImport').addEventListener('click', async function () {
      if (!g.ChooseOVPNFile || !g.ProfileImport) return;
      try {
        var path = await g.ChooseOVPNFile();
        if (!path) return;
        var name = path.split(/[/\\]/).pop().replace(/\.ovpn$/i, '');
        await g.ProfileImport(path, name, '', '');
        await loadProfiles();
      } catch (e) {
        alert('Import failed: ' + (e.message || e));
      }
    });

    document.getElementById('btnPing').addEventListener('click', async function () {
      var profileId = document.getElementById('profileSelect').value;
      if (!profileId || !g.PingTest) return;
      try {
        var ms = await g.PingTest(profileId);
        alert('Latency: ' + ms + ' ms');
      } catch (e) {
        alert('Ping failed: ' + (e.message || e));
      }
    });

    document.getElementById('killSwitch').addEventListener('change', function (e) {
      if (!g.KillSwitchEnable || !g.KillSwitchDisable) return;
      if (e.target.checked) g.KillSwitchEnable(); else g.KillSwitchDisable();
    });
    document.getElementById('autoStart').addEventListener('change', async function (e) {
      if (!g.StartupEnable || !g.StartupDisable) return;
      if (e.target.checked) await g.StartupEnable(); else await g.StartupDisable();
    });
    document.getElementById('autoConnect').addEventListener('change', function (e) {
      if (!g.StartupSetAutoConnect) return;
      g.StartupSetAutoConnect(e.target.checked);
    });

    if (g.StartupIsEnabled) g.StartupIsEnabled().then(function (v) { document.getElementById('autoStart').checked = !!v; });
    if (g.KillSwitchIsEnabled) g.KillSwitchIsEnabled().then(function (v) { document.getElementById('killSwitch').checked = !!v; });
    if (g.StartupGetAutoConnect) g.StartupGetAutoConnect().then(function (v) { document.getElementById('autoConnect').checked = !!v; });

    document.getElementById('btnExportLogs').addEventListener('click', async function () {
      if (!g.LogExport) return;
      var path = g.GetAppDataDir ? await g.GetAppDataDir() : '';
      try {
        await g.LogExport((path ? path + '/' : '') + 'leovpn-export-' + Date.now() + '.log');
        alert('Logs exported');
      } catch (e) {
        alert('Export failed: ' + (e.message || e));
      }
    });
    document.getElementById('logLevel').addEventListener('change', refreshLogs);

    setInterval(refreshState, 1500);
    setInterval(refreshStats, 1000);
    setInterval(refreshLogs, 2000);
    refreshState();
    refreshStats();
    refreshLogs();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
