package persona.platform.notify

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import persona.core.contracts.*
import persona.core.contracts.api.*

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], application = NotifyRestoreApplication::class)
class ReminderPostingTest {
    private val app = ApplicationProvider.getApplicationContext<NotifyRestoreApplication>().apply {
        extensions = object : ExtensionNotificationEnvironment {
            override fun currentScope(): ExtensionNotificationScope? = null
            override fun extensionUi(record: ExtensionNotificationActionRecord): ExtensionUi? = null
        }
    }
    private val manager = app.getSystemService(NotificationManager::class.java)
    private val state = MutableStateFlow<DeviceNotificationPreferences?>(DeviceNotificationPreferences())
    private val preferences = object : NotificationPreferencesSource {
        override val preferences = state
        override suspend fun refreshPreferences() = state.value
    }
    private val sessions = object : SessionsRepository {
        override val machines = MutableStateFlow<List<Machine>>(emptyList())
        override val sessions = MutableStateFlow<List<Session>>(emptyList())
        override suspend fun refresh() = Unit
    }
    private val reminder = NotifyEvent("assistant", "machine", "conversation", title = "Reminder", body = "Ready")

    private fun notifier(): Notifier {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        return Notifier(app, sessions, preferences)
    }

    @Test fun assistantRemindersUseTheExistingHeadsUpChannelEvenWithInputOff() {
        state.value = DeviceNotificationPreferences(input = false)
        notifier().postNotify(reminder)
        val notice = manager.activeNotifications.single().notification
        assertEquals(Notifier.CH_ALERT, notice.channelId)
        assertEquals(NotificationManager.IMPORTANCE_HIGH, manager.getNotificationChannel(notice.channelId).importance)
    }

    @Test fun aRouteResetAfterRefreshDoesNotLoseTheReminderOrExposeLockScreenDetails() {
        val notifier = notifier()
        state.value = null
        notifier.postNotify(reminder, DeviceNotificationPreferences(lockDetails = false))
        val notice = manager.activeNotifications.single().notification
        assertEquals(Notification.VISIBILITY_PRIVATE, notice.visibility)
        assertNotNull(notice.publicVersion)
        assertEquals("Ready", notice.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
    }

    @Test fun ordinaryAlertStillHonorsTheInputPreference() {
        state.value = DeviceNotificationPreferences(input = false)
        notifier().postNotify(reminder.copy(kind = "alert"))
        assertTrue(manager.activeNotifications.isEmpty())
    }

    @Test fun quietHoursStillMakeAssistantRemindersSilent() {
        notifier().postNotify(reminder.copy(quiet = true))
        val notice = manager.activeNotifications.single().notification
        assertEquals(null, notice.sound)
        assertEquals(null, notice.vibrate)
    }
}
