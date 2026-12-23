package socialtest

import "github.com/kipit-labs/kipitid/social"

// VisibilityCase is whether a viewer with Relation to an item's owner sees
// it. Item "" follows the owner's visibility.
type VisibilityCase struct {
	Owner    social.Visibility
	Item     social.Visibility
	Relation social.Relation
	Visible  bool
}

// InFeed is whether the item shows in the viewer's feed: friends' items
// they share, never the viewer's own. An app whose items have no visibility
// of their own (they all follow the owner's) also keeps only Item == "".
func (c VisibilityCase) InFeed() bool { return c.Visible && c.Relation == social.RelationFriends }

// seen is the rule written out by hand, so that CanView and the apps' feed
// SQL are each checked against it rather than against themselves.
var seen = map[social.Visibility][]social.Relation{
	social.VisibilityPrivate: {social.RelationSelf},
	social.VisibilityFriends: {social.RelationSelf, social.RelationFriends},
	social.VisibilityPublic: {social.RelationSelf, social.RelationFriends, social.RelationOutgoing,
		social.RelationIncoming, social.RelationNone},
}

// VisibilityCases is every (owner visibility, item visibility, relation)
// with whether the item shows. A signed-out viewer is RelationNone. With
// RelationBlocked the viewer blocked the owner, with RelationHidden the owner
// blocked them: nothing shows.
var VisibilityCases = visibilityCases()

func visibilityCases() []VisibilityCase {
	relations := []social.Relation{social.RelationSelf, social.RelationFriends, social.RelationOutgoing,
		social.RelationIncoming, social.RelationNone, social.RelationBlocked, social.RelationHidden}
	var out []VisibilityCase
	for _, owner := range social.Visibilities {
		for _, item := range append([]social.Visibility{""}, social.Visibilities...) {
			effective := item
			if item == "" {
				effective = owner
			}
			for _, r := range relations {
				visible := false
				for _, s := range seen[effective] {
					visible = visible || s == r
				}
				out = append(out, VisibilityCase{Owner: owner, Item: item, Relation: r, Visible: visible})
			}
		}
	}
	return out
}
