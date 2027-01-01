import React from 'react';
import { Link, useNavigate } from '@tanstack/react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { logOut } from '../lib/api';
import { sessionQueries } from '@/lib/auth/queries';

const Navbar: React.FC = () => {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const session = useQuery(sessionQueries.current());
  const helpUrl = import.meta.env.VITE_HELP_URL ?? 'http://localhost:4321/docs/';
  const logout = useMutation({
    mutationFn: logOut,
    onSuccess: async () => {
      queryClient.setQueryData(sessionQueries.current().queryKey, null);
      await navigate({ to: '/login', replace: true });
    },
  });
  return (
    <nav className="fixed top-0 left-0 right-0 z-50 bg-white/80 dark:bg-gray-900/80 backdrop-blur-md border-b border-gray-200 dark:border-gray-800">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="flex justify-between h-20 items-center">
          {/* Logo and Brand */}
          <div className="flex items-center">
            <Link to="/" className="flex items-center gap-3 group">
              <img
                className="h-10 w-auto transition-transform group-hover:scale-110"
                src="/qmessentials-logo.svg"
                alt="QMEssentials Logo"
              />
              <span className="text-3xl font-extrabold tracking-tight text-gray-900 dark:text-white">
                QMEssentials
              </span>
            </Link>
          </div>

          <div className="flex items-center gap-4">
            <a href={helpUrl} target="_blank" rel="noopener noreferrer"
              className="text-gray-900 dark:text-white">Help</a>
            {session.data ? (
              <>
                <span className="text-gray-900 dark:text-white">{session.data.userId}</span>
                <Link to="/change-password" className="text-gray-900 dark:text-white">Change Password</Link>
                <button type="button" onClick={() => logout.mutate()} disabled={logout.isPending}
                  className="text-gray-900 dark:text-white">Sign out</button>
              </>
            ) : session.isPending ? null : session.isError ? (
              <span role="alert" className="text-gray-900 dark:text-white">Session unavailable</span>
            ) : <Link to="/login" className="text-gray-900 dark:text-white">Sign in</Link>}
          </div>

        </div>
      </div>
    </nav>
  );
};

export default Navbar;
