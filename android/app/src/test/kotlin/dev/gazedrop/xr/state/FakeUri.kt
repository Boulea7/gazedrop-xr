package android.net

import android.os.Parcel

/**
 * Test-only [Uri] double for pure-JVM unit tests where the Android framework jar is mocked and
 * [Uri.parse] returns null. Declared in `android.net` (while the file lives under the B-zone
 * state test sources) so it can call Uri's package-private constructor and implement the full
 * abstract surface. The share-policy tests only need a non-null identity carrier.
 */
class FakeUri(
    private val uriText: String,
    private val uriPath: String,
) : Uri() {
    override fun getScheme(): String = "content"
    override fun getSchemeSpecificPart(): String = "test$uriPath"
    override fun getEncodedSchemeSpecificPart(): String = "test$uriPath"
    override fun getAuthority(): String = "test"
    override fun getEncodedAuthority(): String? = "test"
    override fun getUserInfo(): String? = null
    override fun getEncodedUserInfo(): String? = null
    override fun getHost(): String = "test"
    override fun getPort(): Int = -1
    override fun getPath(): String = uriPath
    override fun getEncodedPath(): String? = uriPath
    override fun getQuery(): String? = null
    override fun getEncodedQuery(): String? = null
    override fun getFragment(): String? = null
    override fun getEncodedFragment(): String? = null
    override fun getPathSegments(): List<String> = uriPath.trim('/').split('/').filter { it.isNotEmpty() }
    override fun getLastPathSegment(): String? = uriPath.substringAfterLast('/')
    override fun isHierarchical(): Boolean = true
    override fun isRelative(): Boolean = false
    override fun buildUpon(): Builder = throw UnsupportedOperationException("not used by share policy")
    override fun toString(): String = uriText
    override fun compareTo(other: Uri): Int = uriText.compareTo(other.toString())
    override fun writeToParcel(dest: Parcel, flags: Int) = Unit
    override fun describeContents(): Int = 0
}
