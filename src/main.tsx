import { render } from 'preact';
import { App } from './App';
import './styles/global.css';

// Installed/PWA Chrome can enforce landscape through the manifest. Also request
// the same lock when supported (Android), including after the first user gesture.
function requestLandscapeLock(): void {
  if (typeof window === 'undefined' || typeof screen === 'undefined') return;
  var orientation = (screen as unknown as {
    orientation?: { lock?: (type: 'landscape' | 'landscape-primary' | 'landscape-secondary') => Promise<void> };
  }).orientation;
  if (!orientation || typeof orientation.lock !== 'function') return;

  var lock = orientation.lock;
  lock.call(orientation, 'landscape-primary').catch(function () {
    return lock.call(orientation, 'landscape');
  }).catch(function () {});
}

requestLandscapeLock();
window.addEventListener('pointerdown', requestLandscapeLock, { once: true });

var root = document.getElementById('app');
if (root) {
  render(<App />, root);
}

if ('serviceWorker' in navigator) {
  if (import.meta.env.DEV) {
    // Ensure local Vite dev server is never intercepted by a cached Service Worker
    navigator.serviceWorker.getRegistrations().then(function (regs) {
      for (var i = 0; i < regs.length; i++) {
        regs[i].unregister();
      }
    }).catch(function () {});
    if ('caches' in window) {
      window.caches.keys().then(function (keys) {
        for (var i = 0; i < keys.length; i++) {
          if (keys[i].indexOf('glance-') === 0) {
            window.caches.delete(keys[i]);
          }
        }
      }).catch(function () {});
    }
  } else {
    window.addEventListener('load', function () {
      navigator.serviceWorker.register('/sw.js').catch(function () {
        // Ignore SW registration errors on local HTTP or older contexts
      });
    });
  }
}
