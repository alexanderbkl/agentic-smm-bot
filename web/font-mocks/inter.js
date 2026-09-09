const fontFile = `${process.cwd()}/node_modules/next/dist/next-devtools/server/font/geist-latin.woff2`;

module.exports = {
  "https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&display=swap": `
    @font-face {
      font-family: 'Inter';
      font-style: normal;
      font-weight: 400;
      font-display: swap;
      src: url(${fontFile}) format('woff2');
    }
    @font-face {
      font-family: 'Inter';
      font-style: normal;
      font-weight: 500;
      font-display: swap;
      src: url(${fontFile}) format('woff2');
    }
    @font-face {
      font-family: 'Inter';
      font-style: normal;
      font-weight: 600;
      font-display: swap;
      src: url(${fontFile}) format('woff2');
    }
  `,
};
