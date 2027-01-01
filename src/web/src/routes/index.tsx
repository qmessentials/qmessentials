import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { buttonVariants } from '@/components/ui/button'
import { sessionQueries } from '@/lib/auth/queries'
import { hasPermission, requireSession } from '@/lib/permissions'

export const Route = createFileRoute('/')({
  beforeLoad: async ({ context }) => { await requireSession(context.queryClient) },
  component: Home,
})

function Home() {
  const session = useQuery(sessionQueries.current())
  const cards = [
    ...(hasPermission(session.data, 'viewSamples') ? [{
      title: 'Testing',
      actions: [
        { label: 'Samples', path: '/testing/samples' },
      ],
    }] : []),
    ...(hasPermission(session.data, 'manageProducts') ? [{
      title: 'Configuration',
      actions: [{ label: 'Products', path: '/products' }],
    }] : []),
    ...(hasPermission(session.data, 'viewIntegrity') ? [{
      title: 'Result integrity',
      actions: [{ label: 'Review integrity', path: '/integrity' }],
    }] : []),
    ...(hasPermission(session.data, 'manageSubscriptions') ? [{
      title: 'Monitoring',
      actions: [
        { label: 'Subscriptions', path: '/monitoring/subscriptions' },
      ],
    }] : []),
    ...(hasPermission(session.data, 'manageUsers') ? [{
      title: 'Administration',
      actions: [
        { label: 'Users', path: '/users' },
      ],
    }] : []),
  ];

  if (session.isPending) return <p className="p-8">Loading session…</p>
  if (session.isError) return <p role="alert" className="p-8">Unable to check your session. Please try again.</p>
  if (!session.data) return <p className="p-8"><Link to="/login">Sign in</Link> to continue.</p>

  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-12">
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-8">
        {cards.map((card) => (
          <div
            key={card.title}
            className="bg-white dark:bg-gray-800 rounded-2xl shadow-xl border border-gray-200 dark:border-gray-700 overflow-hidden hover:shadow-2xl transition-shadow"
          >
            <div className="p-6">
              <h2 className="text-2xl font-bold text-gray-900 dark:text-white mb-6">
                {card.title}
              </h2>
              <div className="flex flex-wrap gap-4">
                {card.actions.map((action) => (
                  <Link
                    key={action.path}
                    to={action.path}
                    className={buttonVariants({ variant: "outline" })}
                  >
                    {action.label}
                  </Link>
                ))}
              </div>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
