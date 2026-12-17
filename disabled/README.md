# Web app and relays: temporarily offline (Isaac, 2026-12-17)

To bring everything back:

    git mv disabled/api api
    git mv -f disabled/vercel.online.json vercel.json

(vercel.online.json still says "outputDirectory": "offline"; change it to "web".)
