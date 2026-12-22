import { archiveApi } from './archive'
import { authApi } from './auth'
import { copiesApi } from './copies'
import { editionsApi } from './editions'
import { feedsApi } from './feeds'
import { savedApi } from './saved'
import { settingsApi } from './settings'
import { socialApi } from './social'
import { streamApi } from './stream'
import { syncApi } from './sync'
import { topicsApi } from './topics'

export { ApiError } from './http'
export type * from './types'

// Barrel: callers and test spies share this one object.
export const apiClient = {
  ...archiveApi,
  ...authApi,
  ...copiesApi,
  ...editionsApi,
  ...feedsApi,
  ...savedApi,
  ...settingsApi,
  ...socialApi,
  ...streamApi,
  ...syncApi,
  ...topicsApi,
}
