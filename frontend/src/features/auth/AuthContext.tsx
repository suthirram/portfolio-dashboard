import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api, ApiError, onUnauthorized, type User } from '../../lib/api/client'

interface AuthState {
  user: User | null
  loading: boolean
  /** The session ended while the user was signed in; Login explains it. */
  sessionEnded: boolean
  refresh: () => Promise<void>
  setUser: (user: User | null) => void
  logout: () => Promise<void>
}

const isSignedOut = (error: unknown) => error instanceof ApiError && error.status === 401

const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setCurrentUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)
  const [sessionEnded, setSessionEnded] = useState(false)

  const setUser = useCallback((nextUser: User | null) => {
    setCurrentUser(nextUser)
    setSessionEnded(false)
  }, [])

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      setUser(await api.me())
    } catch (e) {
      // 401 here just means no session — render the login screen rather
      // than surfacing the error. Any other failure says nothing about the
      // session, so a signed-in user stays signed in.
      if (isSignedOut(e)) setUser(null)
      else console.error('auth refresh:', e)
    } finally {
      setLoading(false)
    }
  }, [setUser])

  const logout = useCallback(async () => {
    try {
      await api.logout()
    } catch (e) {
      console.error('logout:', e)
    }
    setUser(null)
  }, [setUser])

  useEffect(() => {
    void refresh()
  }, [refresh])

  // A session can end while the app is open (expired, revoked by a password
  // change elsewhere, account hidden). One page usually sends several requests,
  // so one check answers for all of them.
  const signedIn = user !== null
  const checkingRef = useRef(false)
  useEffect(() => {
    if (!signedIn) return
    return onUnauthorized(() => {
      if (checkingRef.current) return
      checkingRef.current = true
      api.me()
        .catch((error: unknown) => {
          if (!isSignedOut(error)) return
          setCurrentUser(null)
          setSessionEnded(true)
        })
        .finally(() => { checkingRef.current = false })
    })
  }, [signedIn])

  const value = useMemo<AuthState>(() => ({ user, loading, sessionEnded, refresh, setUser, logout }),
    [user, loading, sessionEnded, refresh, setUser, logout])
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth outside AuthProvider')
  return ctx
}

// useAuthOptional returns null when called outside an AuthProvider rather
// than throwing. Useful for components that want to soft-degrade in tests
// or other unwrapped render contexts.
export function useAuthOptional(): AuthState | null {
  return useContext(AuthContext)
}
