package persona.core.contracts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import persona.core.contracts.api.AssistantSnapshot
import persona.core.contracts.api.CoreTasksAccess
import persona.core.contracts.api.ManagerRoster
import persona.core.contracts.api.canSearchCoreTasks
import persona.core.contracts.api.coreTasksAccess
import persona.core.contracts.api.hasPersonalTodos

class TasksKernelContractsTest {
    @Test fun onlyTheSelectedOnlineManagerAdvertisesAccess() {
        val roster = JsonCodec.decodeFromString<ManagerRoster>(
            """{"default":"assistant","managers":[
                {"id":"assistant","online":true,"tasks_contracts_v1":true,"tasks_write_routes_v1":true,
                 "tasks_search_v1":true,"module_features":["modules","module.personal-todos"]},
                {"id":"work","online":true,"tasks_contracts_v1":true,"module_features":["modules"]},
                {"id":"old","online":true},
                {"id":"offline","online":false}
            ]}""",
        )
        fun access(id: String) =
            AssistantSnapshot(managerId = id).coreTasksAccess(roster)

        assertEquals(CoreTasksAccess.ReadWrite, access("assistant"))
        assertEquals(CoreTasksAccess.ReadOnly, access("work"))
        assertEquals(CoreTasksAccess.Unavailable, access("old"))
        assertEquals(CoreTasksAccess.Offline, access("offline"))
        assertTrue(roster.managers[0].canSearchCoreTasks)
        assertTrue(roster.managers[0].hasPersonalTodos)
        assertFalse(roster.managers[1].canSearchCoreTasks)
        assertFalse(roster.managers[1].hasPersonalTodos)
    }
}
