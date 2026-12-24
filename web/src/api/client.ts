import { archiveApi } from './archive'
import { authApi } from './auth'
import { copiesApi } from './copies'
import { tagsApi } from './tags'
import { editionsApi } from './editions'
import { feedsApi } from './feeds'
import { intakedApi } from './intaked'
import { karakeepApi } from './karakeep'
import { savedApi } from './saved'
import { settingsApi } from './settings'
import { socialApi } from './social'
import { streamApi } from './stream'
import { syncApi } from './sync'
import { topicsApi } from './topics'
import { viewsApi } from './views'

export { ApiError } from './http'
export type * from './types'

// Barrel: callers and test spies share this one object.
export const apiClient = {
  ...archiveApi,
  ...authApi,
  ...copiesApi,
  ...tagsApi,
  ...editionsApi,
  ...feedsApi,
  ...intakedApi,
  ...karakeepApi,
  ...savedApi,
  ...settingsApi,
  ...socialApi,
  ...streamApi,
  ...syncApi,
  ...topicsApi,
  ...viewsApi,
}
