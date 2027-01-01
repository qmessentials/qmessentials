import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  integrations: [
    starlight({
      title: 'QMEssentials Help',
      social: [],
      sidebar: [
        { label: 'Product home', link: '/' },
        { label: 'Help home', link: '/docs/' },
        { label: 'How-to', items: [{ autogenerate: { directory: 'docs/how-to' } }] },
        { label: 'Understanding', items: [{ autogenerate: { directory: 'docs/understanding' } }] },
        { label: 'Reference', items: [{ autogenerate: { directory: 'docs/reference' } }] },
        { label: 'Tutorials', items: [{ autogenerate: { directory: 'docs/tutorials' } }] },
      ],
    }),
  ],
});
