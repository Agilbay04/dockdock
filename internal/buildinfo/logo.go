package buildinfo

// Logo preserves the supplied opaque outline and tail (52 columns by 18 rows).
// Transparent background alone maps to spaces; paired columns preserve pixel proportions.
const Logo = "##                    ##                            \n" +
	"##########    ##########                            \n" +
	"  ##++++==####@@@@@@##                              \n" +
	"    ##++++========##                                \n" +
	"      ############                                  \n" +
	"          ####                                      \n" +
	"          ##########################################\n" +
	"          ##++======@@@@@@@@@@@@@@@@@@@@@@@@@@@@==##\n" +
	"          ##++++======@@@@@@@@@@@@@@####@@@@======##\n" +
	"          ####++++======@@@@@@@@@@@@####==========##\n" +
	"            ##++++========@@@@@@========############\n" +
	"            ##++++++================####........####\n" +
	"            ####++++++============##............##  \n" +
	"              ####++++++++======##............####  \n" +
	"                ################............####    \n" +
	"                  ####....................####      \n" +
	"                    ####................####        \n" +
	"                        ################            "

// Banner is a human display, never a machine-readable version probe.
func Banner() string { return Logo + "\n\ndockdock " + DisplayVersion + "\n" }
