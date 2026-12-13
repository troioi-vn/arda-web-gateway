// A small woodcut above the connection button. The landscape fades into the terminal.
export function Horizon() {
  return (
    <svg className="horizon" viewBox="0 0 720 230" aria-hidden="true">
      <defs>
        <linearGradient id="mist" x2="0" y2="1">
          <stop offset="45%" stopColor="white" />
          <stop offset="100%" stopColor="white" stopOpacity="0" />
        </linearGradient>
        <linearGradient id="edges">
          <stop stopColor="white" stopOpacity="0" />
          <stop offset=".24" stopColor="white" />
          <stop offset=".76" stopColor="white" />
          <stop offset="1" stopColor="white" stopOpacity="0" />
        </linearGradient>
        <mask id="hills">
          <rect width="720" height="230" fill="url(#mist)" />
        </mask>
        <mask id="fade">
          <rect width="720" height="230" fill="url(#edges)" />
        </mask>
        <path
          id="pine"
          d="M0 0 -4 14 -2 13 -8 25 -4 23 -11 36 -6 34 -14 48 -2 44 -2 54 2 54 2 44 14 48 6 34 11 36 4 23 8 25 2 13 4 14Z"
        />
        <path id="star" d="M0 -8 1 -1 6 0 1 1 0 8 -1 1 -6 0 -1 -1Z" />
      </defs>
      <g mask="url(#fade)">
        <g fill="#d9bd80">
          {Array.from({ length: 72 }, (_, i) => (
            <circle
              key={i}
              cx={(i * 257) % 718}
              cy={8 + ((i * i * 73) % 112)}
              r={(i % 3) * 0.37 + 0.32}
              opacity={0.34 + (i % 4) * 0.15}
            />
          ))}
          <use href="#star" x="243" y="51" />
          <use href="#star" x="470" y="76" />
          <use href="#star" x="520" y="35" />
          <use href="#star" x="154" y="87" />
          <circle cx="360" cy="100" r="56" fill="#e5c38a" />
          <circle cx="360" cy="100" r="62" stroke="currentColor" fill="none" opacity=".6" />
          <circle
            cx="360"
            cy="100"
            r="77"
            stroke="currentColor"
            fill="none"
            opacity=".28"
            strokeDasharray="1 5"
          />
        </g>
        <g mask="url(#hills)" strokeLinejoin="round">
          <path
            fill="#355758"
            stroke="#73918a"
            d="M0 153 74 103 127 133 213 75 245 108 263 103 276 117 300 93 370 149 429 99 439 105 489 66 520 102 531 97 579 134 644 90 720 139V230H0Z"
          />
          <path
            fill="#99afa0"
            d="m161 110 52-35 32 33-20-10-12-17-13 28 1-14-21 17 10-15Zm281-7 47-37 31 36-24-17-4 9-4-22-34 43 12-24Z"
          />
          <path
            fill="#203e41"
            stroke="#527475"
            d="M0 141 65 84 138 139 169 119 226 152 292 124 336 150 402 127 438 146 512 118 582 140 657 104 720 144V230H0Z"
          />
          <path
            fill="#13292b"
            d="m287 166 36-18v-35h-3l9-23 9 23h-3v10h8V91h-3l9-26 9 26h-3v18h8V81l9-36 10 36h-3v48h8v-18h-3l8-22 9 22h-3v37l65 28Z"
          />
          <path
            stroke="#ecc789"
            strokeWidth="2"
            d="M329 119v5m20-26v7m22-18v7m0 7v5m21 12v5m-44 7v6m21-3v6"
          />
          <path
            fill="#12292c"
            d="M0 103 Q87 125 207 169L286 157 344 139 386 143 477 175 600 151 720 116V230H0Z"
          />
          <path stroke="#d1b583" fill="none" d="M360 144q-58 23 15 28t-11 44m-4-72q-44 21 18 25t22 42" />
          {[1, -1].map((side) => (
            <g key={side} fill="#0a1c20" transform={side === 1 ? "" : "translate(720) scale(-1 1)"}>
              {Array.from({ length: 48 }, (_, i) => {
                const x = i * 6;
                const scale = (0.38 + ((i * 67) % 19) / 11) * (1 - x / 360);
                return (
                  <use
                    key={i}
                    href="#pine"
                    transform={`translate(${x},${160 + x * 0.14 - scale * 48}) scale(${scale})`}
                  />
                );
              })}
              <path d="M0 130 285 185 335 230H0Z" />
            </g>
          ))}
        </g>
      </g>
    </svg>
  );
}
