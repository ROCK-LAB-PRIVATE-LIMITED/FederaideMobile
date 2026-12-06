import michroma from './assets/startup-font.json';
import { htmlText } from './uiText';

export const startupHTML = `<!doctype html>
<html><head>
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; font-src data:">
<style>
  @font-face { font-family: Michroma; src: url(data:font/ttf;base64,${michroma}) format('truetype'); }
  * { box-sizing: border-box; }
  body { margin: 0; display: grid; place-items: center; min-height: 100vh; background: #060709; color: #f0f2f5; }
  .mark { display: grid; justify-items: center; gap: 27px; }
  .field {
    position: relative; display: grid; place-items: center; width: min(42vw, 148px); aspect-ratio: 1;
    background: radial-gradient(ellipse, #54ddd12b, #11343113 54%, transparent 72%);
  }
  .orbit {
    position: absolute; inset: 10%; transform: rotate(var(--axis));
    animation: orbit-turn var(--period) infinite linear;
  }
  .orbit::before {
    content: ''; position: absolute; inset: 24% 0; border-radius: 50%;
    border: 1px solid #6de7d751; border-inline-color: #abfff3b5;
    box-shadow: inset 0 0 12px #3ddbd929, 0 0 12px #3ddbd922;
  }
  .orbit::after {
    content: ''; position: absolute; inset: 50% auto auto 0; width: 5px; height: 5px;
    border-radius: 50%; background: #d3fff7; box-shadow: 0 0 12px 2px #5ff3dcb0;
    translate: -50% -50%;
  }
  .orbit:nth-child(1) { --axis: 15deg; --period: 7s; }
  .orbit:nth-child(2) { --axis: 78deg; --period: 9s; animation-direction: reverse; }
  .orbit:nth-child(3) { --axis: 139deg; --period: 11s; }
  .core { width: 10%; aspect-ratio: 1; border-radius: 50%; background: #cdfff7; box-shadow: 0 0 24px 4px #5ff3dc9c; animation: pulse 3s cubic-bezier(.4,0,.2,1) infinite alternate; }
  h1 { margin: 0; font: clamp(16px, 6vw, 30px) Michroma, sans-serif; letter-spacing: .13em; }
  @keyframes orbit-turn { to { transform: rotate(calc(var(--axis) + 360deg)); } }
  @keyframes pulse { to { transform: scale(.54); opacity: .62; } }
  @media (prefers-reduced-motion: reduce) { .orbit, .core { animation: none; } }
</style>
</head><body><main class="mark"><div class="field" aria-hidden="true">
<i class="orbit"></i><i class="orbit"></i><i class="orbit"></i><i class="core"></i>
</div><h1>${htmlText('mobile_lite_app_name')}</h1></main></body></html>`;

