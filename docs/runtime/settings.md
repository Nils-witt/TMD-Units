# Settings

The map shows OpenStreetMap by default. Administrators can switch it to any MapLibre style on the Settings page (e.g. basemap.de's `https://sgx.geodatenzentrum.de/gdz_basemapde_vektor/styles/bm_web_col.json`); it is stored in the database and applies to all users. The Content-Security-Policy then also allows the style URL's origin, so the style's tiles, sprites and fonts must come from that same origin. During `npm run dev`, `VITE_MAP_STYLE_URL` (e.g. in `frontend/.env.local`) overrides the setting.
