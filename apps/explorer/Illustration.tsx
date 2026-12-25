import styles from "./Explorer.module.css";

// 立方体の各面を共通の投影で描画する。ネットワークの実測値は概要のグラフで示す。
export function Illustration() {
  return (
    <svg className={styles.art} viewBox="0 0 550 270" fill="none" aria-hidden>
      <defs>
        <linearGradient id="upper" x2="1" y2=".6">
          <stop stopColor="#91f3ff" /><stop offset="1" stopColor="#4683ff" />
        </linearGradient>
        <linearGradient id="front" x2=".15" y2="1">
          <stop stopColor="#348cff" /><stop offset="1" stopColor="#1444bf" />
        </linearGradient>
        <linearGradient id="side" x2=".5" y2="1">
          <stop stopColor="#194fdd" /><stop offset="1" stopColor="#0a267d" />
        </linearGradient>
        <g id="cube" stroke="#86ddff" strokeLinejoin="round">
          <path fill="url(#front)" d="M-66 0 0 35v72l-66-35Z" />
          <path fill="url(#side)" d="M66 0 0 35v72l66-35Z" />
          <path fill="url(#upper)" d="M-66 0 0-35 66 0 0 35Z" />
          <path opacity=".35" d="M-66 72 0 37l66 35M0 37v-72M-66 64l66 35 66-35" />
        </g>
        <pattern id="grid" width="88" height="46" patternUnits="userSpaceOnUse">
          <path d="M0 0 88 46M0 46 88 0" stroke="#5999ff" strokeOpacity=".27" strokeWidth=".7" />
        </pattern>
      </defs>
      <path fill="url(#grid)" d="M0 0h550v270H0z" />
      <g stroke="#59cdff" strokeWidth="1.4">
        <path d="M15 79 163 156 262 104 434 194 546 135M84 244 521 16M52 27 256 134 403 57 543 130" />
        <path d="M127 187 273 263 523 132M90 67 219 0M390 234 541 155" strokeDasharray="3 6" />
      </g>
      <g fill="#bbf6ff">{[[80,113],[214,129],[399,80],[462,88],[367,213],[140,215],[405,179]].map(([x,y]) =>
        <g key={x}><circle cx={x} cy={y} r="7" opacity=".2"/><circle cx={x} cy={y} r="2.8"/></g>)}</g>
      <use href="#cube" transform="translate(169 26) scale(.36)" opacity=".5"/>
      <use href="#cube" transform="translate(425 35) scale(.6)" opacity=".76"/>
      <use href="#cube" transform="translate(156 132) scale(.68)" opacity=".83"/>
      <use href="#cube" transform="translate(320 77) scale(1.18)" />
      <path fill="white" transform="matrix(1.68 .89 0 1.68 248 93)" d="M6 8h8l9 13v10l-7 4V22Zm20 0h8L24 23l-4-6Z"/>
      <use href="#cube" transform="translate(450 170) scale(.42)" opacity=".8"/>
    </svg>
  );
}
